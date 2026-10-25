package browser

import (
	"context"
	_ "embed"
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
	_ = s.refreshUserID(ctx)
	headers := map[string]string{"Accept": "application/json", "X-Requested-With": "XMLHttpRequest"}
	if method == http.MethodGet {
		headers["Cache-Control"] = "no-store"
	}
	if body != nil {
		headers["Content-Type"] = "application/json"
	}
	if s.creds.APIUser != "" {
		headers[s.site.UserHeader] = s.creds.APIUser
	}
	if s.creds.Token != "" {
		headers["Authorization"] = "Bearer " + s.creds.Token
	}
	s.requestID++
	requestID := strconv.FormatUint(s.requestID, 10)
	args := map[string]any{"id": requestID, "origin": s.site.BaseURL, "path": path, "method": method, "headers": headers, "body": body, "limit": transport.ResponseBodyLimit}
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
	if path == s.site.UserInfoPath || path == s.site.LoginAPIPath {
		if id := transport.UserID(out.Body); id != "" {
			s.creds.APIUser = id
		}
	}
	return out, nil
}
