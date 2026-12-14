package provider

import (
	"context"
	"net/http"
	"net/url"
	"time"

	"auto-check-in/internal/domain"
	"auto-check-in/internal/port"
)

// Only an explicit unchecked status authorizes a POST.
func readCheckInStatus(ctx context.Context, session port.Session, site domain.Site) (bool, *domain.Result) {
	if site.IsSub2API() {
		done, problem := subStatus(ctx, session, site)
		if problem != nil {
			problem.Stage = "status_check"
		}
		return done, problem
	}
	path, err := url.Parse(site.CheckInPath)
	if err != nil {
		r := failure(err)
		return false, &r
	}
	start, _ := domain.DayBounds(time.Now())
	query := path.Query()
	query.Set("month", start.Format("2006-01"))
	path.RawQuery = query.Encode()
	response, err := session.Request(ctx, http.MethodGet, path.String(), nil)
	var problem *domain.Result
	if err != nil {
		r := failure(err)
		problem = &r
	} else if problem = HTTPFailure(response); problem == nil {
		payload, decodeErr := Decode(response.Body)
		if decodeErr == nil && payload["success"] == true {
			data := dataObject(payload)
			if enabled, ok := data["enabled"].(bool); ok && !enabled {
				return false, &domain.Result{Status: domain.NeedsAttention, Message: "站点未开启签到功能，未提交签到", Evidence: "checkin_disabled", Stage: "status_check"}
			}
			stats, _ := data["stats"].(map[string]any)
			checked, hasChecked := data["checked_in"].(bool)
			today, hasToday := stats["checked_in_today"].(bool)
			if (hasChecked || hasToday) && !(hasChecked && hasToday && checked != today) {
				return checked || today, nil
			}
		} else if decodeErr == nil && payload["success"] == false {
			r := Normalize("newapi", response)
			if r.Complete() {
				return true, nil
			}
			problem = &r
		}
		if problem == nil {
			problem = &domain.Result{Status: domain.NeedsAttention, Message: "签到状态响应无效或缺少今日状态，未提交签到", Evidence: "invalid_status", HTTPStatus: response.Status, Advice: "检查站点状态接口；不支持接口签到的站点可配置网页按钮签到。"}
		}
	}
	problem.Stage = "status_check"
	return false, problem
}

func confirmedCheckIn(ctx context.Context, session port.Session, site domain.Site) bool {
	if ctx.Err() != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	done, problem := readCheckInStatus(ctx, session, site)
	return done && problem == nil
}
