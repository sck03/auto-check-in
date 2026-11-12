package browser

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"auto-check-in/internal/domain"
	"auto-check-in/internal/port"
	"auto-check-in/internal/provider"
	"auto-check-in/internal/testsite"
	"github.com/chromedp/chromedp"
)

func TestDashboardRefreshCookieCompatibility(t *testing.T) {
	if os.Getenv("CHECKIN_BROWSER_TEST") != "1" {
		t.Skip("real Chromium integration disabled")
	}
	factory := New(Config{Executable: os.Getenv("CHECKIN_BROWSER_PATH"), TempDir: t.TempDir(), NoSandbox: os.Getenv("CHECKIN_BROWSER_NO_SANDBOX") == "true"})
	defer factory.Close()
	for _, tc := range []struct {
		name                   string
		status                 int
		invalid, wrong, reject bool
	}{
		{name: "restore_and_reuse"}, {name: "revoked", status: 401}, {name: "rate_limit", status: 429}, {name: "outage", status: 503},
		{name: "invalid_bundle", invalid: true}, {name: "wrong_account", wrong: true}, {name: "never_replay_checkin", reject: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := testsite.NewDashboard()
			defer fixture.Close()
			fixture.RefreshStatus, fixture.InvalidBundle, fixture.RejectCheckin = tc.status, tc.invalid, tc.reject
			site := domain.Templates()[2].Site
			site.BaseURL, site.Transport = fixture.Server.URL, "browser"
			base, _ := url.Parse(site.BaseURL)
			creds := domain.Credentials{Method: "cookie", APIUser: "7", Cookies: []domain.Cookie{{Name: "new_api_refresh", Value: "initial-refresh", Domain: base.Hostname(), Path: "/api/user/auth", HTTPOnly: true, SameSite: "Strict"}}}
			if tc.wrong {
				creds.APIUser = "8"
			}
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			session, err := factory.Open(ctx, site, creds)
			if err != nil {
				t.Fatal(err)
			}
			defer session.Close()
			response, err := session.Request(ctx, http.MethodGet, site.UserInfoPath, nil)
			if tc.invalid || tc.wrong {
				if !errors.Is(err, port.ErrManualRequired) {
					t.Fatalf("invalid identity accepted: %v", err)
				}
			} else if tc.status != 0 {
				if err != nil || response.Status != tc.status || (tc.status != 401 && response.RetryAfterSeconds != 30) {
					t.Fatalf("refresh failure lost: %+v %v", response, err)
				}
			} else {
				if err != nil || !provider.Authenticated(response, "7") {
					t.Fatalf("refresh-cookie session rejected: %+v %v", response, err)
				}
				// No storage identity and no persistent access token are required.
				saved, err := session.Snapshot(ctx)
				if err != nil || saved.APIUser != "7" || saved.Token != "" || len(saved.Storage[site.BaseURL]) != 0 {
					t.Fatalf("bad snapshot: %v", err)
				}
				response, err = session.Request(ctx, http.MethodPost, site.CheckInPath, nil)
				want := http.StatusOK
				if tc.reject {
					want = http.StatusUnauthorized
				}
				if err != nil || response.Status != want || fixture.Count("POST /api/user/checkin") != 1 {
					t.Fatalf("mutation repeated or rejected: %+v %v", response, err)
				}
				if fixture.Count("refresh") != 1 {
					t.Fatal("cached access token was not reused")
				}
				session.Close()
				if !tc.reject {
					result, updated := (&provider.Runner{Factory: factory}).Execute(ctx, site, saved)
					if result.Status != domain.AlreadyDone || updated == nil || fixture.Count("refresh") != 2 || fixture.Count("POST /api/user/checkin") != 1 {
						t.Fatalf("rotated cookie was not restored: %+v", result)
					}
				}
			}
			if tc.status != 0 || tc.invalid || tc.wrong {
				if fixture.Count("refresh") != 1 || fixture.Count("POST /api/user/checkin") != 0 {
					t.Fatal("failed refresh replayed or submitted check-in")
				}
			}
			if fixture.Count("login") != 0 {
				t.Fatal("refresh unexpectedly submitted a new login")
			}
		})
	}
}

func TestDashboardAuthResponseRecognition(t *testing.T) {
	for _, body := range []string{`<html>challenge</html>`, `{"code":"AUTH_SESSION_REVOKED"}`, `{"success":false}`} {
		if dashboardUnauthorized(port.Response{Status: 401, Body: []byte(body)}) {
			t.Fatal("unrecognized response enabled refresh")
		}
	}
	if dashboardUnauthorized(port.Response{Status: 503, Body: []byte(`{"code":"AUTH_UNAUTHORIZED"}`)}) {
		t.Fatal("outage enabled refresh")
	}
	if !dashboardUnauthorized(port.Response{Status: 401, Body: []byte(`{"code":"AUTH_UNAUTHORIZED"}`)}) {
		t.Fatal("missing modern authentication detection")
	}
}

func TestLoginResponseReadersBoundedAndReleased(t *testing.T) {
	if os.Getenv("CHECKIN_BROWSER_TEST") != "1" {
		t.Skip("real Chromium integration disabled")
	}
	// HTTP/1.1 Chromium permits six connections per origin. Keep them all busy
	// while asserting our smaller four-reader budget, without queuing a seventh.
	started := make(chan struct{}, 6)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/oauth/linuxdo" {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Write([]byte(`{"padding":"` + strings.Repeat("x", 2048)))
			w.(http.Flusher).Flush()
			started <- struct{}{}
			<-r.Context().Done()
			return
		}
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte("<title>Reader budget</title>"))
	}))
	defer server.Close()
	factory := New(Config{Executable: os.Getenv("CHECKIN_BROWSER_PATH"), TempDir: t.TempDir(), NoSandbox: os.Getenv("CHECKIN_BROWSER_NO_SANDBOX") == "true"})
	defer factory.Close()
	site := domain.Templates()[2].Site
	site.BaseURL = server.URL
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	raw, err := factory.Open(ctx, site, domain.Credentials{Method: "cookie"})
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	driver := raw.(*Session)
	if err = driver.runSite(ctx, cdpEvaluate(`void Array.from({length:6},(_,i)=>fetch('/api/oauth/linuxdo?request='+i,{cache:'no-store'}))`, nil)); err != nil {
		t.Fatal(err)
	}
	for range 6 {
		select {
		case <-started:
		case <-ctx.Done():
			t.Fatal("fixture requests did not start")
		}
	}
	deadline := time.Now().Add(time.Second)
	for len(driver.responseReaders) != 4 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if len(driver.responseReaders) != 4 {
		t.Fatal("response readers were not bounded at four")
	}
	raw.Close()
	deadline = time.Now().Add(2 * time.Second)
	for len(driver.responseReaders) != 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if len(driver.responseReaders) != 0 || factory.Stats().Active != 0 {
		t.Fatal("closed session retained response readers or pool capacity")
	}
}

func TestRepeatedDashboardSessionsReleaseResources(t *testing.T) {
	if os.Getenv("CHECKIN_BROWSER_TEST") != "1" {
		t.Skip("real Chromium integration disabled")
	}
	fixture := testsite.NewDashboard()
	defer fixture.Close()
	factory := New(Config{Executable: os.Getenv("CHECKIN_BROWSER_PATH"), TempDir: t.TempDir(), IdleTimeout: time.Minute, NoSandbox: os.Getenv("CHECKIN_BROWSER_NO_SANDBOX") == "true"})
	defer factory.Close()
	site := domain.Templates()[2].Site
	site.BaseURL = fixture.Server.URL
	base, _ := url.Parse(site.BaseURL)
	creds := domain.Credentials{Method: "cookie", APIUser: "7", Cookies: []domain.Cookie{{Name: "new_api_refresh", Value: "initial-refresh", Domain: base.Hostname(), Path: "/api/user/auth", HTTPOnly: true}}}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	for range 12 {
		session, err := factory.Open(ctx, site, creds)
		if err != nil {
			t.Fatal(err)
		}
		response, err := session.Request(ctx, http.MethodGet, site.UserInfoPath, nil)
		if err != nil || !provider.Authenticated(response, "7") {
			session.Close()
			t.Fatalf("repeated session failed: %v", err)
		}
		creds, err = session.Snapshot(ctx)
		session.Close()
		if err != nil {
			t.Fatal(err)
		}
		if factory.Stats().Active != 0 {
			t.Fatal("session capacity leaked")
		}
	}
	if factory.Stats().Starts != 1 || fixture.Count("refresh") != 12 {
		t.Fatal("browser process or authentication was not reused as expected")
	}
	factory.Close()
	runtime.GC()
	runtime.ReadMemStats(&after)
	t.Logf("12 session cycles; browser starts=1, active=0; Go heap before=%d after=%d bytes (not total process memory)", before.HeapAlloc, after.HeapAlloc)
}

func TestDashboardRefreshLockCancellationAndExpiry(t *testing.T) {
	if os.Getenv("CHECKIN_BROWSER_TEST") != "1" {
		t.Skip("real Chromium integration disabled")
	}
	fixture := testsite.NewDashboard()
	defer fixture.Close()
	factory := New(Config{Executable: os.Getenv("CHECKIN_BROWSER_PATH"), TempDir: t.TempDir(), NoSandbox: os.Getenv("CHECKIN_BROWSER_NO_SANDBOX") == "true"})
	defer factory.Close()
	site := domain.Templates()[2].Site
	site.BaseURL = fixture.Server.URL
	base, _ := url.Parse(site.BaseURL)
	creds := domain.Credentials{Method: "cookie", APIUser: "7", Cookies: []domain.Cookie{{Name: "new_api_refresh", Value: "initial-refresh", Domain: base.Hostname(), Path: "/api/user/auth", HTTPOnly: true}}}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	raw, err := factory.Open(ctx, site, creds)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	driver := raw.(*Session)
	// Simulate the site's own refresh holding the shared Web Lock.
	lock := `new Promise(ready=>{navigator.locks.request('new-api:auth-refresh',()=>new Promise(release=>{globalThis.releaseFixtureAuthLock=release;ready(true)}))})`
	if err = driver.runSite(ctx, cdpEvaluate(lock, nil, chromedp.EvalAwaitPromise)); err != nil {
		t.Fatal(err)
	}
	op, stop := context.WithTimeout(ctx, 300*time.Millisecond)
	_, err = raw.Request(op, http.MethodGet, site.UserInfoPath, nil)
	stop()
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("lock wait did not cancel: %v", err)
	}
	if err = driver.runSite(ctx, cdpPoll(`!globalThis[Symbol.for('auto-check-in.requests')]?.pending.size`, nil), cdpEvaluate(`globalThis.releaseFixtureAuthLock()`, nil)); err != nil {
		t.Fatal(err)
	}
	if fixture.Count("refresh") != 0 {
		t.Fatal("canceled lock waiter dispatched refresh")
	}
	response, err := raw.Request(ctx, http.MethodGet, site.UserInfoPath, nil)
	if err != nil || !provider.Authenticated(response, "7") {
		t.Fatalf("request after lock release failed: %v", err)
	}
	// The next mutation must refresh first, then submit exactly once.
	expired := *driver.dashboardAuth.Load()
	expired.ExpiresAt = 1
	driver.dashboardAuth.Store(&expired)
	response, err = raw.Request(ctx, http.MethodPost, site.CheckInPath, nil)
	if err != nil || response.Status != 200 || fixture.Count("refresh") != 2 || fixture.Count("POST /api/user/checkin") != 1 {
		t.Fatalf("expired-token mutation failed: %+v %v", response, err)
	}
}
