package browser

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"auto-check-in/internal/domain"
	"auto-check-in/internal/port"
	"auto-check-in/internal/provider"
)

func TestBoundPageRequiresCurrentIdentityBeforeCheckIn(t *testing.T) {
	if os.Getenv("CHECKIN_BROWSER_TEST") != "1" {
		t.Skip("set CHECKIN_BROWSER_TEST=1 for real Chromium integration")
	}
	factory := New(Config{Executable: os.Getenv("CHECKIN_BROWSER_PATH"), TempDir: t.TempDir(), NoSandbox: os.Getenv("CHECKIN_BROWSER_NO_SANDBOX") == "true"})
	defer factory.Close()
	for _, tc := range []struct {
		name, user, method string
		already            bool
		want               string
		posts              int32
	}{
		{"missing", "", "cookie", false, domain.NeedsAttention, 0},
		{"malformed", "{", "cookie", false, domain.NeedsAttention, 0},
		{"wrong", `{"id":"two"}`, "cookie", false, domain.NeedsAttention, 0},
		{"missing_password_session", "", "password", false, domain.NeedsAttention, 0},
		{"missing_already_done", "", "cookie", true, domain.NeedsAttention, 0},
		{"matching", `{"id":"one"}`, "cookie", false, domain.Succeeded, 1},
		{"matching_already_done", `{"id":"one"}`, "cookie", true, domain.AlreadyDone, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var posts atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/submit" {
					posts.Add(1)
					w.WriteHeader(http.StatusNoContent)
					return
				}
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				fmt.Fprintf(w, `<script>if(%s)localStorage.setItem('user',%s)</script><button id="checkin" onclick="fetch('/submit',{method:'POST'}).then(()=>document.querySelector('#done').hidden=false)">签到</button><div id="done" hidden>签到成功</div>`, jsonJS(tc.user), jsonJS(tc.user))
				if tc.already {
					fmt.Fprint(w, `<script>document.querySelector('#done').hidden=false</script>`)
				}
			}))
			defer server.Close()
			site := domain.Templates()[2].Site
			site.BaseURL, site.Adapter, site.Transport, site.CheckInPath = server.URL, "browser", "browser", "/daily"
			site.Selectors.CheckIn, site.Selectors.Success = "#checkin", "#done"
			creds := domain.Credentials{Method: tc.method, Username: "one", Password: "fixture-password", APIUser: "one", CookieHeader: "session=two"}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			result, saved := (&provider.Runner{Factory: factory}).Execute(ctx, site, creds)
			if result.Status != tc.want || posts.Load() != tc.posts {
				t.Fatalf("identity guard: result=%+v posts=%d", result, posts.Load())
			}
			if !result.Complete() && saved != nil {
				t.Fatal("rejected identity replaced the saved session")
			}
		})
	}
}

func TestPageSnapshotCannotReuseStaleBoundIdentity(t *testing.T) {
	if os.Getenv("CHECKIN_BROWSER_TEST") != "1" {
		t.Skip("set CHECKIN_BROWSER_TEST=1 for real Chromium integration")
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/user/self" {
			fmt.Fprint(w, `{"success":true,"data":{"id":"two"}}`)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, `<title>Page snapshot fixture</title>`)
	}))
	defer server.Close()
	factory := New(Config{Executable: os.Getenv("CHECKIN_BROWSER_PATH"), TempDir: t.TempDir(), NoSandbox: os.Getenv("CHECKIN_BROWSER_NO_SANDBOX") == "true"})
	defer factory.Close()
	site := domain.Templates()[2].Site
	site.BaseURL, site.Adapter, site.Transport = server.URL, "browser", "browser"
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	raw, err := factory.Open(ctx, site, domain.Credentials{Method: "cookie", APIUser: "one", CookieHeader: "session=two"})
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	if _, err := raw.Snapshot(ctx); !errors.Is(err, port.ErrManualRequired) {
		t.Fatalf("missing current page identity accepted: %v", err)
	}
	// A read can update the current API identity, but cannot replace the account
	// binding that the page driver must check before saving or submitting.
	if _, err := raw.Request(ctx, http.MethodGet, site.UserInfoPath, nil); err != nil {
		t.Fatal(err)
	}
	if err := raw.(*Session).run(ctx, cdpEvaluate(`localStorage.setItem('user','{"id":"two"}')`, nil)); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Snapshot(ctx); !errors.Is(err, port.ErrManualRequired) {
		t.Fatalf("current API response overwrote the bound identity: %v", err)
	}
}
