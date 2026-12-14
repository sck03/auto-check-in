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
			// Observe script execution on the popup itself. A second HTTP request
			// would also test browser networking after the CDP session detaches.
			const executed = "Popup script executed"
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				fmt.Fprintf(w, `<title>Paused popup</title><script>document.title=%q</script>`, executed)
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
			// Target creation can precede auto-attachment. Wait for Chromium to
			// confirm the actual debugger pause before simulating handler failure.
			created, stopWaiting := context.WithTimeout(ctx, 5*time.Second)
			defer stopWaiting()
			attached := cdp.Events(created, browser, target.AttachedToTarget)
			_, err = cdp.Call(ctx, rootTarget, runtime.Evaluate, runtime.EvaluateParams{Expression: "setTimeout(()=>window.open(" + jsonJS(server.URL) + "),0)", UserGesture: &yes})
			if err != nil {
				t.Fatal(err)
			}
			var popup target.ID
			for event, err := range attached {
				if err != nil {
					t.Fatal(err)
				}
				if info := event.TargetInfo; info.Type == "page" && info.OpenerID == rootTarget.TargetID {
					if !event.WaitingForDebugger {
						t.Fatal("popup was not paused on creation")
					}
					popup = info.TargetID
					break
				}
			}
			stopWaiting()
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
			before, err := cdp.Call(ctx, browser, target.GetTargetInfo, target.GetTargetInfoParams{TargetID: popup})
			if err != nil || before.TargetInfo.Title == executed {
				t.Fatal("popup fixture was not paused before failure cleanup", err)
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
			deadline, stop := context.WithTimeout(ctx, 6*time.Second)
			defer stop()
			for {
				remaining, err := cdp.Call(deadline, browser, target.GetTargets, target.GetTargetsParams{})
				if err != nil {
					t.Fatal(err)
				}
				found := false
				for _, info := range remaining.TargetInfos {
					if info.TargetID == popup {
						found = true
						if !canceled && info.Title == executed {
							return
						}
					}
				}
				if !found {
					if !canceled {
						t.Fatal("cleanup closed a popup with a live handler")
					}
					return
				}
				select {
				case <-deadline.Done():
					t.Fatalf("popup did not reach expected state after cleanup (canceled=%v)", canceled)
				case <-time.After(25 * time.Millisecond):
				}
			}
		})
	}
}
