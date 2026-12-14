package provider

import (
	"auto-check-in/internal/domain"
	"auto-check-in/internal/port"
	"context"
	"encoding/json"
	"net/http"
	"strings"
)

// Only explicitly selected protocols can authorize a submission.
type subProtocol struct{ suffix, checked, reward string }

var subProtocols = map[string]subProtocol{
	"sub_user":   {"", "claimed_today", "amount"},
	"sub_redeem": {"", "checked_in", "reward"},
	"sub_pro":    {"/status", "checked_in_today", "reward_amount"},
}

func subData(body []byte) map[string]any {
	payload, err := Decode(body)
	if err != nil || payload["code"] != json.Number("0") {
		return nil
	}
	return dataObject(payload)
}

func subAmount(value any) *int64 {
	n, ok := value.(json.Number)
	if !ok {
		return nil
	}
	return domain.SubAmount(n)
}

func siteBalance(site domain.Site, resp port.Response) *int64 {
	if site.IsSub2API() {
		return subAmount(subData(resp.Body)["balance"])
	}
	return Balance(resp)
}

func subStatus(ctx context.Context, s port.Session, site domain.Site) (bool, *domain.Result) {
	p, ok := subProtocols[site.Adapter]
	if !ok {
		return false, &domain.Result{Status: domain.NeedsAttention, Evidence: "invalid_config", Message: "未知的 Sub2API 签到协议"}
	}
	resp, err := s.Request(ctx, http.MethodGet, site.CheckInPath+p.suffix, nil)
	if err != nil {
		r := failure(err)
		return false, &r
	}
	if r := HTTPFailure(resp); r != nil {
		return false, r
	}
	data := subData(resp.Body)
	done, known := data[p.checked].(bool)
	if known && done {
		return true, nil
	}
	enabled, valid := data["enabled"].(bool)
	if site.Adapter == "sub_redeem" {
		reward := subAmount(data[p.reward])
		_, present := data["enabled"]
		valid = reward != nil && (!present || valid)
		enabled = valid && *reward > 0 && (!present || enabled)
	}
	if !known || !valid {
		return false, &domain.Result{Status: domain.NeedsAttention, Evidence: "invalid_status", Message: "未确认今日状态或领取条件，请检查签到协议"}
	}
	if !enabled {
		return false, &domain.Result{Status: domain.NeedsAttention, Evidence: "checkin_disabled", Message: "站点未开启签到或当前暂无奖励，未提交签到"}
	}
	return false, nil
}

func subResult(site domain.Site, resp port.Response) domain.Result {
	payload, _ := Decode(resp.Body)
	if resp.Status == 400 || resp.Status == 409 || resp.Status == 200 {
		if payload["reason"] == "CHECKIN_ALREADY_CLAIMED" || payload["code"] == "CHECKIN_ALREADY_CLAIMED" || alreadyPattern.MatchString(strings.TrimSpace(message(payload))) {
			return domain.Result{Status: domain.AlreadyDone, Message: "站点确认今日已签到", Evidence: "provider_already_done", HTTPStatus: resp.Status}
		}
	}
	if r := HTTPFailure(resp); r != nil && resp.Status < 500 {
		return *r
	}
	data := dataObject(payload)
	protocol := subProtocols[site.Adapter]
	// Some sites echo the configured reward even if nothing was claimed.
	// Conflicting or missing evidence always requires a read-only status check.
	confirmed := false
	for _, key := range []string{"success", protocol.checked, "status"} {
		value, present := data[key]
		if !present {
			continue
		}
		confirmed = value == true
		if key == "status" {
			confirmed = value == "success" || value == "claimed" || value == "checked_in"
		}
		if !confirmed {
			break
		}
	}
	if resp.Status >= 200 && resp.Status < 300 && payload["code"] == json.Number("0") && confirmed {
		return domain.Result{Status: domain.Succeeded, Message: "站点确认签到成功", Evidence: "provider_acknowledgement", Reward: subAmount(data[protocol.reward]), BalanceAfter: subAmount(data["new_balance"])}
	}
	return domain.Result{Status: domain.Unverified, Evidence: "missing_acknowledgement", Message: "未收到明确签到回执，请核对站点结果", HTTPStatus: resp.Status, RetryAfterSeconds: resp.RetryAfterSeconds}
}
