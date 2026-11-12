package browser

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"auto-check-in/internal/port"
	"auto-check-in/internal/transport"
	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/chromedp"
)

func dashboardUnauthorized(response port.Response) bool {
	var body struct {
		Code string `json:"code"`
	}
	return response.Status == http.StatusUnauthorized && json.Unmarshal(response.Body, &body) == nil &&
		(body.Code == "AUTH_UNAUTHORIZED" || body.Code == "AUTH_TOKEN_EXPIRED")
}

func (s *Session) dashboardToken() string {
	if auth := s.dashboardAuth.Load(); auth != nil && auth.ExpiresAt > time.Now().Unix() {
		return auth.AccessToken
	}
	return ""
}

func (s *Session) dashboardIdentity() error {
	if auth := s.dashboardAuth.Load(); auth != nil {
		if s.expectedUser != "" && auth.UserID() != s.expectedUser {
			return fmt.Errorf("站点返回的登录身份与此账号不符，原会话未更新：%w", port.ErrManualRequired)
		}
		s.creds.APIUser = auth.UserID()
	}
	return nil
}

// Refresh only a positively identified New API browser session. Legacy sites
// never receive a speculative refresh request. The site's own Web Lock guards
// cookie rotation across the SPA and all tabs in this account's context.
func (s *Session) recoverDashboardAuth(ctx context.Context, rejectedToken string) (port.Response, bool, error) {
	var present bool
	tab := s.siteContext(ctx)
	err := s.runOn(tab, ctx, func(ctx context.Context) error {
		result, err := cdp.Call(ctx, chromedp.FromContext(ctx).Target, network.GetCookies, network.GetCookiesParams{URLs: []string{s.site.BaseURL + transport.DashboardRefreshPath}})
		if err != nil {
			return err
		}
		for _, cookie := range result.Cookies {
			if cookie.Name == "new_api_refresh" && cookie.Value != "" {
				present = true
				break
			}
		}
		return nil
	})
	if err != nil || !present {
		return port.Response{}, false, err
	}
	// A login/refresh response may have arrived while /self was in flight.
	if token := s.dashboardToken(); token != "" && token != rejectedToken {
		return port.Response{}, true, s.dashboardIdentity()
	}
	response, err := s.fetch(ctx, http.MethodPost, transport.DashboardRefreshPath, nil, map[string]string{"Accept": "application/json", "Cache-Control": "no-store"}, true)
	if err != nil {
		if ctx.Err() != nil {
			return response, true, ctx.Err()
		}
		return response, true, fmt.Errorf("New API 会话续期未完成，请重新保存登录会话：%w", port.ErrManualRequired)
	}
	if response.Status < 200 || response.Status >= 300 {
		return response, true, nil
	}
	auth := transport.ParseDashboardAuth(response.Body)
	if auth == nil || auth.ExpiresAt <= time.Now().Unix() {
		return response, true, fmt.Errorf("New API 会话续期未返回有效身份和访问令牌：%w", port.ErrManualRequired)
	}
	s.dashboardAuth.Store(auth)
	return port.Response{}, true, s.dashboardIdentity()
}
