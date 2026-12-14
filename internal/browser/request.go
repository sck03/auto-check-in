package browser

import (
	"context"
	_ "embed"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"auto-check-in/internal/domain"
	"auto-check-in/internal/port"
	"auto-check-in/internal/transport"
	"github.com/chromedp/chromedp"
)

//go:embed request.js
var requestScript string

func (s *Session) Request(ctx context.Context, method, path string, body any) (port.Response, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.request(ctx, method, path, body)
}

func (s *Session) request(ctx context.Context, method, path string, body any) (port.Response, error) {
	var out port.Response
	if err := domain.ValidatePath(path); err != nil {
		return out, err
	}
	if err := s.refreshUserID(ctx); err != nil && s.site.IsSub2API() {
		return out, err
	}
	if err := s.dashboardIdentity(); err != nil {
		return out, err
	}
	// Refresh an observed expired token before a mutation; never replay a POST.
	if auth := s.dashboardAuth.Load(); auth != nil && s.dashboardToken() == "" {
		response, recovered, err := s.recoverDashboardAuth(ctx, "")
		if err != nil || response.Status != 0 {
			return response, err
		}
		if !recovered {
			return out, fmt.Errorf("New API 会话已过期，请重新登录：%w", port.ErrManualRequired)
		}
	}
	token := s.dashboardToken()
	out, err := s.fetch(ctx, method, path, body, s.requestHeaders(method, body, token), false)
	// Only the read-only identity check may be retried, and only once. This also
	// recovers restored refresh cookies when the SPA's bootstrap was not captured.
	if err == nil && !s.site.IsSub2API() && dashboardUnauthorized(out) && method == http.MethodGet && path == s.site.UserInfoPath {
		response, recovered, refreshErr := s.recoverDashboardAuth(ctx, token)
		if refreshErr != nil || response.Status != 0 {
			return response, refreshErr
		}
		if recovered {
			out, err = s.fetch(ctx, method, path, body, s.requestHeaders(method, body, s.dashboardToken()), false)
		}
	}
	if err == nil && out.Status >= 200 && out.Status < 300 && (path == s.site.UserInfoPath || path == s.site.LoginAPIPath) {
		if id := transport.SiteUserID(s.site, out.Body); id != "" {
			s.creds.APIUser = id
			if s.site.IsSub2API() {
				s.browserToken = true
			}
		}
	}
	return out, err
}

func (s *Session) requestHeaders(method string, body any, token string) map[string]string {
	headers := map[string]string{"Accept": "application/json", "X-Requested-With": "XMLHttpRequest"}
	if method == http.MethodGet {
		headers["Cache-Control"] = "no-store"
	}
	if body != nil {
		headers["Content-Type"] = "application/json"
	}
	if s.creds.APIUser != "" && s.site.UserHeader != "" {
		headers[s.site.UserHeader] = s.creds.APIUser
	}
	if token == "" {
		token = s.creds.Token
	}
	if token != "" {
		headers["Authorization"] = "Bearer " + token
	}
	return headers
}

func (s *Session) fetch(ctx context.Context, method, path string, body any, headers map[string]string, authRefresh bool) (port.Response, error) {
	var out port.Response
	s.requestID++
	requestID := strconv.FormatUint(s.requestID, 10)
	args := map[string]any{"id": requestID, "origin": s.site.BaseURL, "path": path, "method": method, "headers": headers, "body": body, "limit": transport.ResponseBodyLimit, "authRefresh": authRefresh}
	expression := "(" + requestScript + ")(" + jsonJS(args) + ")"
	var value struct {
		Status     int    `json:"status"`
		Body       string `json:"body"`
		RetryAfter string `json:"retryAfter"`
	}
	tab := s.siteContext(ctx)
	// Canceling a CDP await does not cancel JavaScript's fetch. Abort in the
	// originating tab while it is still alive, including response-body streaming.
	cancelExpression := "(" + requestScript + ")(" + jsonJS(map[string]string{"origin": s.site.BaseURL, "cancel": requestID}) + ")"
	stopAbort := context.AfterFunc(ctx, func() {
		cleanup, cancel := context.WithTimeout(tab, 2*time.Second)
		defer cancel()
		_ = s.runOn(tab, cleanup, cdpEvaluate(cancelExpression, nil))
	})
	defer stopAbort()
	err := s.runOn(tab, ctx, cdpEvaluate(expression, &value, chromedp.EvalAwaitPromise))
	if err != nil {
		if method != "GET" {
			return out, port.ErrUncertain
		}
		return out, err
	}
	if value.Status == 0 {
		return out, s.loginDiagnostic(ctx, "请求 "+method+" "+path+" 时未找到本站页面，请完成授权并返回站点")
	}
	out = port.Response{Status: value.Status, Body: []byte(value.Body), RetryAfterSeconds: transport.ParseRetryAfter(value.RetryAfter, time.Now())}
	return out, nil
}
