package browser

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"auto-check-in/internal/domain"
	"auto-check-in/internal/port"
	"github.com/chromedp/chromedp"
)

func TestBrowserRequestCanceledBeforeDispatch(t *testing.T) {
	if os.Getenv("CHECKIN_BROWSER_TEST") != "1" {
		t.Skip("real Chromium integration disabled")
	}
	var unexpected atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/unexpected" {
			unexpected.Add(1)
		}
		fmt.Fprint(w, "ok")
	}))
	defer server.Close()
	factory := New(Config{Executable: os.Getenv("CHECKIN_BROWSER_PATH"), TempDir: t.TempDir(), NoSandbox: os.Getenv("CHECKIN_BROWSER_NO_SANDBOX") == "true"})
	defer factory.Close()
	site := domain.Templates()[2].Site
	site.BaseURL = server.URL
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	session, err := factory.Open(ctx, site, domain.Credentials{Method: "cookie"})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	for range 8 {
		for _, method := range []string{"GET", "POST"} {
			op, stop := context.WithCancel(ctx)
			stop()
			_, err := session.Request(op, method, "/unexpected", nil)
			want := context.Canceled
			if method == "POST" {
				want = port.ErrUncertain
			}
			if !errors.Is(err, want) {
				t.Fatalf("already-canceled %s lost its cancellation or uncertainty: %v", method, err)
			}
		}
	}
	driver := session.(*Session)
	driver.mu.Lock()
	driver.requestID++
	id := strconv.FormatUint(driver.requestID, 10)
	driver.mu.Unlock()
	// Reproduce the CDP ordering race deterministically: cancellation reaches the
	// document before a delayed original Evaluate reaches it.
	abort := "(" + requestScript + ")(" + jsonJS(map[string]string{"origin": site.BaseURL, "cancel": id}) + ")"
	if err := driver.runSite(ctx, cdpEvaluate(abort, nil, chromedp.EvalAwaitPromise)); err != nil {
		t.Fatal(err)
	}
	args := map[string]any{"id": id, "origin": site.BaseURL, "path": "/unexpected", "method": "GET", "headers": map[string]string{}, "body": nil, "limit": 1024}
	delayed := "(" + requestScript + ")(" + jsonJS(args) + ")"
	if err := driver.runSite(ctx, cdpEvaluate(delayed, nil, chromedp.EvalAwaitPromise)); err == nil || !strings.Contains(err.Error(), "AbortError") {
		t.Fatalf("delayed canceled request was not rejected before fetch: %v", err)
	}
	response, err := session.Request(ctx, "GET", "/ready", nil)
	if err != nil || response.Status != http.StatusOK || string(response.Body) != "ok" {
		t.Fatalf("previous cancellation affected the next request: response=%+v err=%v", response, err)
	}
	if unexpected.Load() != 0 {
		t.Fatal("a canceled request reached the server")
	}
}
