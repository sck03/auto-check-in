package provider

import (
	"auto-check-in/internal/domain"
	"auto-check-in/internal/port"
	"auto-check-in/internal/security"
	"auto-check-in/internal/transport"
	"context"
	"errors"
	"fmt"
	"time"
)

type Runner struct {
	Factory  port.SessionFactory
	Registry Registry
	Now      func() time.Time
}

func (r *Runner) Capacity() port.Capacity {
	if source, ok := r.Factory.(port.CapacitySource); ok {
		return source.Capacity()
	}
	return port.Capacity{}
}

func (r *Runner) TryReserveTransport(transport string) (port.TransportReservation, bool) {
	if source, ok := r.Factory.(port.TransportReserver); ok {
		return source.TryReserveTransport(transport)
	}
	return nil, true
}

func (r *Runner) Execute(ctx context.Context, site domain.Site, c domain.Credentials) (result domain.Result, updated *domain.Credentials) {
	stage := "prepare"
	var before *int64
	defer func() {
		if result.Stage == "" {
			result.Stage = stage
		}
		result.BalanceBefore = before
		result.Unit = site.Unit
		result.QuotaPerUnit = site.QuotaPerUnit
		result.Message = security.Redact(result.Message, c)
		result.Advice = security.Redact(result.Advice, c)
		if updated != nil {
			result.Message = security.Redact(result.Message, *updated)
			result.Advice = security.Redact(result.Advice, *updated)
		}
	}()
	registry := r.Registry
	if registry == nil {
		registry = defaultRegistry
	}
	adapter, ok := registry[site.Adapter]
	if !ok {
		return domain.Result{Status: domain.NeedsAttention, Message: "未注册的站点适配器"}, nil
	}
	if adapter.RequiresFreshLogin && c.Method == "cookie" {
		return domain.Result{Status: domain.NeedsAttention, Message: "AgentRouter 需要重新登录触发签到；请选择密码或 OAuth 登录方式", Evidence: "login_required"}, nil
	}
	now := r.Now
	if now == nil {
		now = time.Now
	}
	at := now()
	if reset := site.EarliestTime(at); at.Before(reset) {
		return domain.Result{Status: domain.Failed, Message: "尚未到北京时间 " + reset.Format("15:04") + "，未执行本日签到", Evidence: "before_reset", Advice: "请在站点重置后执行，本次不占用今日签到次数。"}, nil
	}
	working := c
	if adapter.RequiresFreshLogin {
		working = FreshLoginCredentials(site, c)
	}
	stage = "open_session"
	site = site.ForAccount(c.Method)
	session, err := r.Factory.Open(ctx, site, working)
	if err != nil {
		return failure(err), nil
	}
	defer session.Close()
	verified := false
	verifiedUser := c.APIUser
	defer func() {
		// A rejected identity must never become the expected identity of a later run.
		if !verified {
			return
		}
		snapshot, e := session.Snapshot(ctx)
		if e != nil || snapshot.Validate(site) != nil {
			return
		}
		if verifiedUser != "" && snapshot.APIUser != verifiedUser {
			result = domain.Result{Status: domain.Unverified, Message: "执行期间用户身份发生变化，原会话未更新；请核对站点结果", Evidence: "session_invalid"}
			return
		}
		updated = &snapshot
	}()
	stage = "session_check"
	valid := false
	checkIdentity := site.Adapter != "browser" && site.Adapter != "x666"
	if checkIdentity && !adapter.RequiresFreshLogin && !(site.IsSub2API() && site.Transport == "http" && c.Token == "") {
		resp, e := session.Request(ctx, "GET", site.UserInfoPath, nil)
		if e != nil {
			return failure(e), nil
		}
		valid = SiteAuthenticated(site, resp, c.APIUser)
		verified = valid
		if valid {
			verifiedUser = transport.SiteUserID(site, resp.Body)
			before = siteBalance(site, resp)
		}
		// A timeout, outage, challenge or wrong identity is not proof that the
		// saved session expired. Reauthentication can revoke other sessions.
		if !valid && (c.Method == "cookie" || !sessionExpired(resp)) {
			if f := HTTPFailure(resp); f != nil {
				return *f, nil
			}
			return domain.Result{Status: domain.NeedsAttention, Message: "保存的会话未通过用户身份验证：" + responseMessage(resp, "会话失效、用户 ID 不符或响应缺少用户信息"), Evidence: "session_invalid", HTTPStatus: resp.Status, Advice: "点击浏览器登录，确认是此账号后保存会话；Cookie 登录还需正确的 API 用户 ID。"}, nil
		}
	}
	var login port.Response
	if site.Adapter == "browser" && c.Method != "cookie" {
		if page, ok := session.(port.PageSession); ok {
			valid, err = page.PreparePageCheckIn(ctx)
			if err != nil {
				return failure(err), nil
			}
		}
	}
	if c.Method != "cookie" && !valid {
		stage = "login"
		login, err = session.Login(ctx)
		if err != nil {
			return failure(err), nil
		}
		if f := siteLoginFailure(site, login); f != nil {
			return *f, nil
		}
		if site.Adapter == "browser" && c.APIUser != "" && transport.UserID(login.Body) != "" && !Authenticated(login, c.APIUser) {
			return identityFailure(login), nil
		}
		if checkIdentity {
			identity := login
			if site.IsSub2API() && site.Transport == "http" || transport.SiteUserID(site, identity.Body) == "" {
				identity, err = session.Request(ctx, "GET", site.UserInfoPath, nil)
				if err != nil {
					return failure(err), nil
				}
			}
			if f := HTTPFailure(identity); f != nil {
				return *f, nil
			}
			id := transport.SiteUserID(site, identity.Body)
			if !SiteAuthenticated(site, identity, c.APIUser) || site.IsSub2API() && !transport.SubLoginMatches(login.Body, id) {
				return identityFailure(identity), nil
			}
			verified = true
			verifiedUser = id
			before = siteBalance(site, identity)
		}
	}
	stage = "checkin"
	result, err = adapter.CheckIn(ctx, session, site, login)
	if err != nil {
		return failure(err), nil
	}
	if !checkIdentity {
		verified = result.Complete()
	}
	if result.Status == domain.AlreadyDone && result.Evidence == "status_api" && result.BalanceAfter == nil {
		result.BalanceAfter = before
	}
	if checkIdentity && result.BalanceAfter == nil && result.Complete() {
		refresh, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		if resp, e := session.Request(refresh, "GET", site.UserInfoPath, nil); e == nil && SiteAuthenticated(site, resp, verifiedUser) {
			result.BalanceAfter = siteBalance(site, resp)
		}
	}
	return result, nil
}

func failure(err error) domain.Result {
	switch {
	case errors.Is(err, port.ErrUncertain):
		return domain.Result{Status: domain.Unverified, Message: err.Error(), Evidence: "uncertain_request", Advice: "操作可能已生效，请先在站点核对，避免重复提交。"}
	case errors.Is(err, port.ErrManualRequired), errors.Is(err, port.ErrBrowserUnavailable):
		return domain.Result{Status: domain.NeedsAttention, Message: err.Error(), Evidence: "manual_required", Advice: "点击浏览器登录，完成登录或验证后保存会话，再手动重试。"}
	case errors.Is(err, context.Canceled):
		return domain.Result{Status: domain.Interrupted, Message: "任务因程序退出而中断，请核对站点结果", Evidence: "cancelled_context"}
	case errors.Is(err, context.DeadlineExceeded):
		return domain.Result{Status: domain.Failed, Message: "执行超时：" + err.Error(), Evidence: "timeout", Retryable: true, Advice: "检查站点与网络；持续超时可在设置中增加任务超时。"}
	default:
		return domain.Result{Status: domain.Failed, Message: fmt.Sprintf("连接或执行失败：%v", err), Evidence: "transport_error", Retryable: true, Advice: "检查网络、代理和站点配置，具体错误见上方。"}
	}
}
