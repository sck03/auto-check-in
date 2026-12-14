package provider

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"auto-check-in/internal/domain"
	"auto-check-in/internal/transport"
)

func TestSubProtocols(t *testing.T) {
	template, _ := domain.TemplateByID("sub2api")
	for _, tc := range []struct{ adapter, path, statusPath, checked, reward string }{
		{"sub_user", "/api/v1/user/checkin", "/api/v1/user/checkin", "claimed_today", "amount"},
		{"sub_redeem", "/api/v1/redeem/checkin", "/api/v1/redeem/checkin", "checked_in", "reward"},
		{"sub_pro", "/api/v1/redeem/checkin", "/api/v1/redeem/checkin/status", "checked_in_today", "reward_amount"},
	} {
		t.Run(tc.adapter, func(t *testing.T) {
			var posts, logins atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("New-Api-User") != "" {
					t.Error("unexpected New API header")
				}
				if r.URL.Path == "/api/v1/auth/login" && r.Method == "POST" {
					logins.Add(1)
					var data map[string]string
					if json.NewDecoder(r.Body).Decode(&data) != nil || data["email"] != "fixture@example.test" || data["username"] != "" || r.Header.Get("Authorization") != "" {
						t.Error("invalid login request")
					}
					fmt.Fprint(w, `{"code":0,"data":{"access_token":"local-test","user":{"id":17}}}`)
					return
				}
				if r.Header.Get("Authorization") != "Bearer local-test" {
					t.Error("missing authentication")
					w.WriteHeader(401)
					return
				}
				switch {
				case r.URL.Path == "/api/v1/auth/me" && r.Method == "GET":
					fmt.Fprint(w, `{"code":0,"data":{"id":17,"balance":1.000001}}`)
				case r.URL.Path == tc.statusPath && r.Method == "GET":
					fmt.Fprintf(w, `{"code":0,"data":{"enabled":true,"%s":%t,"reward":0.123456}}`, tc.checked, posts.Load() != 0)
				case r.URL.Path == tc.path && r.Method == "POST":
					posts.Add(1)
					fmt.Fprintf(w, `{"code":0,"data":{"success":true,"%s":0.123456,"new_balance":1.123457}}`, tc.reward)
				default:
					t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
					http.NotFound(w, r)
				}
			}))
			defer server.Close()
			site := template.Site
			site.Adapter, site.CheckInPath, site.BaseURL = tc.adapter, tc.path, server.URL
			if err := site.Validate(true); err != nil {
				t.Fatal(err)
			}
			runner := Runner{Factory: transport.Factory{}}
			result, next := runner.Execute(t.Context(), site, domain.Credentials{Method: "password", Username: "fixture@example.test", Password: "fixture"})
			if result.Status != domain.Succeeded || next == nil || next.APIUser != "17" || result.BalanceBefore == nil || *result.BalanceBefore != 1000001 || result.Reward == nil || *result.Reward != 123456 || result.BalanceAfter == nil || *result.BalanceAfter != 1123457 {
				t.Fatalf("%+v", result)
			}
			result, _ = runner.Execute(t.Context(), site, *next)
			if result.Status != domain.AlreadyDone || posts.Load() != 1 || logins.Load() != 1 {
				t.Fatalf("%+v posts=%d logins=%d", result, posts.Load(), logins.Load())
			}
		})
	}
}

func TestSubCheckInEvidence(t *testing.T) {
	const ready = `{"code":0,"data":{"enabled":true,"claimed_today":false}}`
	const done = `{"code":0,"data":{"claimed_today":true}}`
	const rewardOnly = `{"code":0,"data":{"amount":1}}`
	for _, tc := range []struct {
		name, status, ack, recheck, want string
		reads, posts                     int32
	}{
		{"already", done, "", "", domain.AlreadyDone, 1, 0},
		{"missing flag", `{"code":0,"data":{"enabled":true}}`, "", "", domain.NeedsAttention, 1, 0},
		{"missing code", `{"data":{"enabled":true,"claimed_today":false}}`, "", "", domain.NeedsAttention, 1, 0},
		{"disabled", `{"code":0,"data":{"enabled":false,"claimed_today":false}}`, "", "", domain.NeedsAttention, 1, 0},
		{"rate limit", "429", "", "", domain.Failed, 1, 0},
		{"missing evidence", ready, rewardOnly, ready, domain.Unverified, 2, 1},
		{"conflicting evidence", ready, `{"code":0,"data":{"amount":1,"status":"failed","success":true}}`, ready, domain.Unverified, 2, 1},
		{"rechecked", ready, rewardOnly, done, domain.AlreadyDone, 2, 1},
		{"lost response", ready, "500", done, domain.AlreadyDone, 2, 1},
		{"zero reward", ready, `{"code":0,"data":{"success":true,"amount":0}}`, "", domain.Succeeded, 1, 1},
		{"two factor", "", "", "", domain.NeedsAttention, 0, 0},
		{"different identity", "", "", "", domain.NeedsAttention, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var reads, posts atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/api/v1/auth/login":
					if tc.name == "two factor" {
						fmt.Fprint(w, `{"code":0,"data":{"requires_2fa":true}}`)
						return
					}
					fmt.Fprint(w, `{"code":0,"data":{"access_token":"test-local","user":{"id":7}}}`)
				case "/api/v1/auth/me":
					if tc.name == "different identity" {
						fmt.Fprint(w, `{"code":0,"data":{"id":9}}`)
						return
					}
					fmt.Fprint(w, `{"code":0,"data":{"id":7}}`)
				case "/api/v1/user/checkin":
					if r.Method == "POST" {
						posts.Add(1)
						if tc.ack == "500" {
							w.WriteHeader(500)
							return
						}
						fmt.Fprint(w, tc.ack)
						return
					}
					if reads.Add(1) > 1 {
						fmt.Fprint(w, tc.recheck)
						return
					}
					if tc.status == "429" {
						w.Header().Set("Retry-After", "90")
						w.WriteHeader(429)
						return
					}
					fmt.Fprint(w, tc.status)
				default:
					t.Errorf("unexpected route %s", r.URL.Path)
					http.NotFound(w, r)
				}
			}))
			defer server.Close()
			template, _ := domain.TemplateByID("sub2api")
			site := template.Site
			site.BaseURL = server.URL
			r, next := (&Runner{Factory: transport.Factory{}}).Execute(t.Context(), site, domain.Credentials{Method: "password", Username: "fixture@example.test", Password: "fixture"})
			if r.Status != tc.want || posts.Load() != tc.posts || reads.Load() != tc.reads || tc.reads == 0 && next != nil {
				t.Fatalf("%+v posts=%d reads=%d", r, posts.Load(), reads.Load())
			}
			if tc.status == "429" && r.RetryAfterSeconds != 90 || tc.name == "zero reward" && (r.Reward == nil || *r.Reward != 0) {
				t.Fatalf("%+v", r)
			}
		})
	}
}
