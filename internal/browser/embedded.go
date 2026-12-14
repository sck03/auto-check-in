package browser

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"time"

	"auto-check-in/internal/domain"
	"auto-check-in/internal/port"
	"auto-check-in/internal/transport"
	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"
)

type frameReceipt struct {
	OK   *bool `json:"ok"`
	User struct {
		ID json.Number `json:"id"`
	} `json:"user"`
	Checked     *bool `json:"checkedIn"`
	Eligibility *struct {
		Enabled  bool `json:"enabled"`
		Eligible bool `json:"eligible"`
	} `json:"eligibility"`
	Already *bool `json:"alreadyCheckedIn"`
	Entry   struct {
		Amount json.Number `json:"amount"`
		Unit   string      `json:"unit"`
	} `json:"entry"`
}

// Only observe the embedded application's own completed requests. No URL query,
// authorization or cookies are copied between the parent and child origins.
func (s *Session) embeddedCheckIn(ctx context.Context, origin string) (domain.Result, error) {
	ctx, cancel := context.WithTimeout(ctx, 35*time.Second)
	defer cancel()
	tab := s.siteContext(ctx)
	target := chromedp.FromContext(tab).Target
	events := cdp.Events(ctx, target, network.ResponseReceived)
	if err := s.navigateCheckInTab(ctx, tab); err != nil {
		return domain.Result{}, err
	}
	var frame cdp.FrameID
	var loader cdp.LoaderID
	for ev, err := range events {
		if err != nil {
			break
		}
		u, err := url.Parse(ev.Response.URL)
		if err != nil || u.Scheme+"://"+u.Host != origin || ev.FrameID == "" || ev.LoaderID == "" {
			continue
		}
		if frame == "" && u.Path != "/api/me" || frame != "" && (u.Path != "/api/checkin" || frame != ev.FrameID || loader != ev.LoaderID) {
			continue
		}
		if ev.Response.Status != 200 {
			break
		}
		var body []byte
		for i := 0; i < 25 && ctx.Err() == nil; i++ {
			r, err := cdp.Call(ctx, target, network.GetResponseBody, network.GetResponseBodyParams{RequestID: ev.RequestID})
			if err == nil {
				body = r.Body
				break
			}
			select {
			case <-ctx.Done():
			case <-time.After(80 * time.Millisecond):
			}
		}
		var data frameReceipt
		if len(body) > transport.ResponseBodyLimit || json.Unmarshal(body, &data) != nil || data.OK != nil && !*data.OK {
			break
		}
		if frame != "" {
			if data.Already == nil || data.User.ID != "" && data.User.ID.String() != s.creds.APIUser || !*data.Already && data.OK == nil && data.Entry.Amount == "" {
				break
			}
			return s.frameResult(data, *data.Already), nil
		}
		if data.User.ID.String() == "" || data.User.ID.String() != s.creds.APIUser || data.Checked == nil {
			break
		}
		if *data.Checked {
			return s.frameResult(data, true), nil
		}
		if e := data.Eligibility; e != nil && e.Enabled && !e.Eligible {
			return domain.Result{Status: domain.Failed, Evidence: "not_eligible", Message: "当前未满足站点消费条件，未提交签到"}, nil
		}
		if s.siteContext(ctx) != tab {
			return domain.Result{}, port.ErrManualRequired
		}
		if err := s.checkPageIdentity(ctx); err != nil {
			return domain.Result{}, err
		}
		if err := clickFrame(ctx, target, ev.FrameID, ev.LoaderID, origin); err != nil {
			return domain.Result{}, err
		}
		frame, loader = ev.FrameID, ev.LoaderID
	}
	if frame != "" {
		return domain.Result{}, port.ErrUncertain
	}
	return domain.Result{}, fmt.Errorf("未能核实内嵌签到页及用户身份，请检查主站登录和签到入口：%w", port.ErrManualRequired)
}

func (s *Session) frameResult(data frameReceipt, already bool) domain.Result {
	r := domain.Result{Status: domain.Succeeded, Message: "内嵌签到页确认签到成功", Evidence: "embedded_checkin"}
	if already {
		r.Status = domain.AlreadyDone
		r.Message = "内嵌签到页确认今日已签到"
	}
	if data.Entry.Unit == s.site.Unit {
		r.Reward = domain.SubAmount(data.Entry.Amount)
	}
	return r
}

// Pin the current document, not just a frame ID that can survive navigation.
func clickFrame(ctx context.Context, t *chromedp.Target, id cdp.FrameID, loader cdp.LoaderID, origin string) error {
	tree, err := cdp.Call(ctx, t, page.GetFrameTree, cdp.Empty{})
	if err != nil {
		return err
	}
	valid := false
	for _, child := range tree.FrameTree.ChildFrames {
		if child.Frame.ID == id && child.Frame.LoaderID == loader && child.Frame.SecurityOrigin == origin {
			valid = true
		}
	}
	if !valid {
		return port.ErrManualRequired
	}
	world, err := cdp.Call(ctx, t, page.CreateIsolatedWorld, page.CreateIsolatedWorldParams{FrameID: id, WorldName: "checkin-button"})
	if err != nil {
		return err
	}
	yes := true
	// The status response may arrive before the UI enables its button. Repeat
	// only a definite no-click result, never a failed or ambiguous evaluation.
	expr := `(()=>{const b=document.querySelector('#checkinButton');if(location.origin!==` + jsonJS(origin) + `||!b||b.disabled||!b.checkVisibility()||b.textContent.trim()!=='立即签到')return false;b.click();return true})()`
	wait, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	for {
		result, err := cdp.Call(wait, t, runtime.Evaluate, runtime.EvaluateParams{ContextID: world.ExecutionContextID, Expression: expr, ReturnByValue: &yes})
		if err != nil || result.ExceptionDetails != nil || result.Result == nil {
			return port.ErrUncertain
		}
		switch string(result.Result.Value) {
		case "true":
			return nil
		case "false":
			select {
			case <-wait.Done():
				return port.ErrManualRequired
			case <-time.After(150 * time.Millisecond):
			}
		default:
			return port.ErrUncertain
		}
	}
}
