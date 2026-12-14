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
	"auto-check-in/internal/transport"
)

func TestEmbeddedCheckIn(t *testing.T) {
	if os.Getenv("CHECKIN_BROWSER_TEST") != "1" {
		t.Skip("requires Chromium")
	}
	factory := New(Config{Executable: os.Getenv("CHECKIN_BROWSER_PATH"), TempDir: t.TempDir(), NoSandbox: os.Getenv("CHECKIN_BROWSER_NO_SANDBOX") == "true"})
	defer factory.Close()
	for _, tc := range []struct {
		name, user, eligibility, receipt, status string
		wantErr                                  error
		posts                                    int32
	}{
		{"delayed button", `7`, `true`, `{"ok":true,"alreadyCheckedIn":false,"entry":{"amount":0.000001,"unit":"USD"}}`, domain.Succeeded, nil, 1},
		{"different user", `8`, `true`, ``, "", port.ErrManualRequired, 0},
		{"ineligible", `7`, `false`, ``, domain.Failed, nil, 0},
		{"missing receipt", `7`, `true`, `{}`, "", port.ErrUncertain, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var posts atomic.Int32
			child := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/api/me":
					fmt.Fprintf(w, `{"ok":true,"user":{"id":%s},"checkedIn":false,"eligibility":{"enabled":true,"eligible":%s}}`, tc.user, tc.eligibility)
				case "/api/checkin":
					if r.Method != "POST" {
						t.Error("expected POST")
					}
					posts.Add(1)
					fmt.Fprint(w, tc.receipt)
				default:
					w.Header().Set("Content-Type", "text/html; charset=utf-8")
					fmt.Fprint(w, `<button id="checkinButton" disabled>立即签到</button><script>fetch('/api/me').then(r=>r.json()).then(()=>setTimeout(()=>checkinButton.disabled=false,250)); checkinButton.onclick=()=>fetch('/api/checkin',{method:'POST'})</script>`)
				}
			}))
			defer child.Close()
			parent := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				fmt.Fprint(w, `<script>localStorage.setItem('auth_user','{"id":7}')</script>`)
				if r.URL.Path == "/daily" {
					fmt.Fprintf(w, `<iframe src="%s/"></iframe>`, child.URL)
				}
			}))
			defer parent.Close()
			template, _ := domain.TemplateByID("arcane")
			site := template.Site
			site.BaseURL, site.CheckInPath = parent.URL, "/daily"
			ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
			defer cancel()
			s, err := factory.open(ctx, site, domain.Credentials{Method: "linuxdo", APIUser: "7"}, false)
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			result, err := s.embeddedCheckIn(ctx, child.URL)
			if !errors.Is(err, tc.wantErr) || result.Status != tc.status || posts.Load() != tc.posts {
				t.Fatalf("result=%+v err=%v posts=%d", result, err, posts.Load())
			}
			if tc.status == domain.Succeeded && (result.Reward == nil || *result.Reward != 1) {
				t.Fatalf("wrong reward: %+v", result)
			}
		})
	}
}

func TestSubBrowserAccountOnHTTPDefault(t *testing.T) {
	if os.Getenv("CHECKIN_BROWSER_TEST") != "1" {
		t.Skip("requires Chromium")
	}
	factory := New(Config{Executable: os.Getenv("CHECKIN_BROWSER_PATH"), TempDir: t.TempDir(), NoSandbox: os.Getenv("CHECKIN_BROWSER_NO_SANDBOX") == "true"})
	defer factory.Close()
	var posts atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" || r.URL.Path == "/login" {
			fmt.Fprint(w, "<html>fixture</html>")
			return
		}
		if r.Header.Get("Authorization") != "Bearer test-local" || r.Header.Get("New-Api-User") != "" {
			http.Error(w, "unauthorized", 401)
			return
		}
		switch r.URL.Path {
		case "/api/v1/auth/me":
			fmt.Fprint(w, `{"code":0,"data":{"id":7,"balance":1.000001}}`)
		case "/api/v1/user/checkin":
			if r.Method == "POST" {
				posts.Add(1)
				fmt.Fprint(w, `{"code":0,"data":{"success":true,"amount":0.000001}}`)
				return
			}
			fmt.Fprintf(w, `{"code":0,"data":{"claimed_today":%t,"enabled":true}}`, posts.Load() > 0)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	template, _ := domain.TemplateByID("sub2api")
	site := template.Site
	site.BaseURL = server.URL
	runner := provider.Runner{Factory: transport.Factory{Browser: factory}}
	creds := domain.Credentials{Method: "linuxdo", APIUser: "7", Storage: map[string]map[string]string{site.BaseURL: {"auth_user": `{"id":7}`, "auth_token": "test-local"}}}
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	for _, want := range []string{domain.Succeeded, domain.AlreadyDone} {
		result, next := runner.Execute(ctx, site, creds)
		if result.Status != want || next == nil || next.Token != "" || posts.Load() != 1 {
			t.Fatalf("result=%+v updated=%t posts=%d", result, next != nil, posts.Load())
		}
		creds = *next
	}
}
