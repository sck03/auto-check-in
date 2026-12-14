package provider

import (
	"auto-check-in/internal/domain"
	"auto-check-in/internal/port"
	"context"
	"errors"
	"maps"
)

type Adapter struct {
	RequiresFreshLogin bool
	CheckIn            func(context.Context, port.Session, domain.Site, port.Response) (domain.Result, error)
}
type Registry map[string]Adapter

var defaultRegistry = Registry{
	"newapi":      {CheckIn: apiCheckIn},
	"anyrouter":   {CheckIn: apiCheckIn},
	"x666":        {CheckIn: mintCheckIn},
	"agentrouter": {RequiresFreshLogin: true, CheckIn: loginCheckIn},
	"browser":     {CheckIn: pageCheckIn},
	"arcane":      {CheckIn: pageCheckIn},
	"sub_user":    {CheckIn: apiCheckIn},
	"sub_redeem":  {CheckIn: apiCheckIn},
	"sub_pro":     {CheckIn: apiCheckIn},
}

// Registries are assembled before workers start and are immutable thereafter.
// Customization receives a copy so it cannot alter another runner's defaults.
func DefaultRegistry() Registry { return maps.Clone(defaultRegistry) }

func loginCheckIn(_ context.Context, _ port.Session, _ domain.Site, login port.Response) (domain.Result, error) {
	return Normalize("agentrouter", login), nil
}

func pageCheckIn(ctx context.Context, session port.Session, _ domain.Site, _ port.Response) (domain.Result, error) {
	return session.PageCheckIn(ctx)
}

func apiCheckIn(ctx context.Context, session port.Session, site domain.Site, _ port.Response) (domain.Result, error) {
	if err := domain.ValidatePath(site.CheckInPath); err != nil {
		return domain.Result{Status: domain.NeedsAttention, Message: "签到接口路径无效，请检查站点配置", Evidence: "invalid_config"}, nil
	}
	done, problem := readCheckInStatus(ctx, session, site)
	if problem != nil {
		return *problem, nil
	}
	if done {
		return domain.Result{Status: domain.AlreadyDone, Message: "签到状态接口确认今日已签到", Evidence: "status_api"}, nil
	}
	response, err := session.Request(ctx, "POST", site.CheckInPath, map[string]any{})
	if err != nil {
		if errors.Is(err, port.ErrUncertain) && confirmedCheckIn(ctx, session, site) {
			return domain.Result{Status: domain.AlreadyDone, Message: "响应丢失后，状态接口确认今日已签到", Evidence: "status_api"}, nil
		}
		return domain.Result{}, err
	}
	var result domain.Result
	if site.IsSub2API() {
		result = subResult(site, response)
	} else {
		result = Normalize(site.Adapter, response)
	}
	if result.Status == domain.Unverified && confirmedCheckIn(ctx, session, site) {
		return domain.Result{Status: domain.AlreadyDone, Message: "响应不明确，状态接口确认今日已签到", Evidence: "status_api"}, nil
	}
	return result, nil
}
