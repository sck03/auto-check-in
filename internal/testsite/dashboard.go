package testsite

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"time"
)

// Dashboard models New API rc.40: memory-only access token, nested identity and
// a rotating HttpOnly cookie restricted to the auth path. It contacts no IdP.
type Dashboard struct {
	Server        *httptest.Server
	RefreshStatus int
	InvalidBundle bool
	RejectCheckin bool
	mu            sync.Mutex
	calls         map[string]int
	cookie        string
	token         string
	checked       bool
}

func NewDashboard() *Dashboard {
	s := &Dashboard{calls: make(map[string]int), cookie: "initial-refresh"}
	s.Server = httptest.NewServer(http.HandlerFunc(s.serveDashboard))
	return s
}

func (s *Dashboard) Close()                { s.Server.Close() }
func (s *Dashboard) Count(name string) int { s.mu.Lock(); defer s.mu.Unlock(); return s.calls[name] }

func (s *Dashboard) serveDashboard(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	write := func(v any) { _ = json.NewEncoder(w).Encode(v) }
	if r.URL.Path == "/login" {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, `<title>New API fixture</title><button onclick="fetch('/api/oauth/linuxdo').then(r=>r.json()).then(()=>document.title='signed in')">使用 LinuxDO 继续</button>`)
		return
	}
	if r.URL.Path == "/api/oauth/linuxdo" || r.URL.Path == "/api/user/auth/refresh" {
		name := "login"
		if r.URL.Path == "/api/user/auth/refresh" {
			name = "refresh"
			s.calls[name]++
			if r.Method != http.MethodPost || r.Header.Get("Authorization") != "" || r.Header.Get("Origin") != s.Server.URL {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if s.RefreshStatus != 0 {
				w.Header().Set("Retry-After", "30")
				w.WriteHeader(s.RefreshStatus)
				fmt.Fprint(w, `{"success":false,"code":"AUTH_SESSION_REVOKED","message":"Session revoked"}`)
				return
			}
			cookie, err := r.Cookie("new_api_refresh")
			if err != nil || cookie.Value != s.cookie {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
		} else {
			s.calls[name]++
		}
		s.cookie = fmt.Sprintf("rotated-%d-%d", s.calls["login"], s.calls["refresh"])
		s.token = "access-" + s.cookie
		http.SetCookie(w, &http.Cookie{Name: "new_api_refresh", Value: s.cookie, Path: "/api/user/auth", HttpOnly: true, SameSite: http.SameSiteStrictMode})
		if s.InvalidBundle {
			fmt.Fprint(w, `{"success":true,"data":{"user":{"id":7}}}`)
			return
		}
		write(map[string]any{"success": true, "data": map[string]any{
			"access_token": s.token, "token_type": "Bearer", "access_expires_at": time.Now().Add(time.Hour).Unix(),
			"user": map[string]any{"id": 7}, "session": map[string]any{"sid": "fixture-session", "current": true},
		}})
		return
	}
	if r.URL.Path != "/api/user/self" && r.URL.Path != "/api/user/checkin" {
		http.NotFound(w, r)
		return
	}
	s.calls[r.Method+" "+r.URL.Path]++
	if s.token == "" || r.Header.Get("Authorization") != "Bearer "+s.token {
		w.WriteHeader(http.StatusUnauthorized)
		fmt.Fprint(w, `{"success":false,"code":"AUTH_UNAUTHORIZED","message":"Unauthorized, invalid access token"}`)
		return
	}
	if r.URL.Path == "/api/user/self" {
		fmt.Fprint(w, `{"success":true,"data":{"id":7,"quota":1000}}`)
		return
	}
	if r.Method == http.MethodGet {
		write(map[string]any{"success": true, "data": map[string]any{"stats": map[string]any{"checked_in_today": s.checked}}})
		return
	}
	if s.RejectCheckin {
		w.WriteHeader(http.StatusUnauthorized)
		fmt.Fprint(w, `{"success":false,"code":"AUTH_UNAUTHORIZED"}`)
		return
	}
	s.checked = true
	fmt.Fprint(w, `{"success":true,"message":"签到成功","data":{"quota_awarded":500}}`)
}
