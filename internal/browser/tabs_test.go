package browser

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/cdproto/target"
	"github.com/chromedp/chromedp"
)

func TestFailedPopupAttachmentReleasesPausedPage(t *testing.T) {
	if os.Getenv("CHECKIN_BROWSER_TEST") != "1" {
		t.Skip("real Chromium integration disabled")
	}
	for _, canceled := range []bool{false, true} {
		t.Run(fmt.Sprintf("target_canceled=%v", canceled), func(t *testing.T) {
			executed := make(chan struct{}, 1)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/executed" {
					select {
					case executed <- struct{}{}:
					default:
					}
					return
				}
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				fmt.Fprint(w, `<title>Paused popup</title><script>fetch('/executed')</script>`)
			}))
			defer server.Close()
			factory := New(Config{Executable: os.Getenv("CHECKIN_BROWSER_PATH"), TempDir: t.TempDir(), NoSandbox: os.Getenv("CHECKIN_BROWSER_NO_SANDBOX") == "true"})
			defer factory.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			process, err := factory.startProcess(ctx, false)
			if err != nil {
				t.Fatal(err)
			}
			defer process.Close()
			browser := chromedp.FromContext(process.ctx).Browser
			yes := true
			if _, err = cdp.Call(ctx, browser, target.SetAutoAttach, target.SetAutoAttachParams{
				AutoAttach: true, WaitForDebuggerOnStart: true, Flatten: &yes,
				Filter: target.Filter{{Type: "page"}, {Exclude: true}},
			}); err != nil {
				t.Fatal(err)
			}
			rootTarget := chromedp.FromContext(process.ctx).Target
			_, err = cdp.Call(ctx, rootTarget, runtime.Evaluate, runtime.EvaluateParams{Expression: "setTimeout(()=>window.open(" + jsonJS(server.URL) + "),0)", UserGesture: &yes})
			if err != nil {
				t.Fatal(err)
			}
			var popup target.ID
			for until := time.Now().Add(3 * time.Second); time.Now().Before(until) && popup == ""; {
				pages, err := cdp.Call(ctx, browser, target.GetTargets, target.GetTargetsParams{})
				if err != nil {
					t.Fatal(err)
				}
				for _, info := range pages.TargetInfos {
					if info.Type == "page" && info.OpenerID == rootTarget.TargetID {
						popup = info.TargetID
					}
				}
				if popup == "" {
					time.Sleep(25 * time.Millisecond)
				}
			}
			if popup == "" {
				t.Fatal("popup was not created")
			}
			tabCtx, closeTab := chromedp.NewContext(process.ctx, chromedp.WithTargetID(popup), chromedp.WithDetachOnCancel())
			defer closeTab()
			watchdog := time.AfterFunc(5*time.Second, closeTab)
			if err := chromedp.Do(tabCtx); err != nil {
				t.Fatal(err)
			}
			watchdog.Stop()
			select {
			case <-executed:
				t.Fatal("popup fixture was not paused before failure cleanup")
			default:
			}
			tab := &sessionTab{ctx: tabCtx, cancel: closeTab}
			session := &Session{ctx: process.ctx, tabs: map[target.ID]*sessionTab{popup: tab}}
			if canceled {
				// The initialization watchdog cancels and detaches this handler before
				// failure cleanup runs. Only the browser connection remains usable.
				closeTab()
			}
			done := make(chan struct{})
			go func() {
				session.discardPendingTab(popup, tab, true)
				close(done)
			}()
			select {
			case <-done:
			case <-time.After(3 * time.Second):
				t.Fatal("popup cleanup waited on a detached target")
			}
			if len(session.tabs) != 0 {
				t.Fatal("failed popup remained tracked")
			}
			if !canceled {
				select {
				case <-executed:
				case <-time.After(3 * time.Second):
					t.Fatal("popup remained frozen after its attachment failed")
				}
				return
			}
			deadline, stop := context.WithTimeout(ctx, 3*time.Second)
			defer stop()
			for {
				remaining, err := cdp.Call(deadline, browser, target.GetTargets, target.GetTargetsParams{})
				if err != nil {
					t.Fatal(err)
				}
				found := false
				for _, info := range remaining.TargetInfos {
					found = found || info.TargetID == popup
				}
				if !found {
					break
				}
				select {
				case <-deadline.Done():
					t.Fatal("canceled popup remained open and could stay frozen")
				case <-time.After(25 * time.Millisecond):
				}
			}
		})
	}
}
