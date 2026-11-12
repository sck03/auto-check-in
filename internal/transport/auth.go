package transport

import (
	"encoding/json"
	"strings"
)

const DashboardRefreshPath = "/api/user/auth/refresh"

// DashboardAuth is the New API console login/refresh envelope. Access tokens
// are short-lived; browser sessions retain them in memory, never localStorage.
type DashboardAuth struct {
	AccessToken string `json:"access_token"`
	TokenType   string `json:"token_type"`
	ExpiresAt   int64  `json:"access_expires_at"`
	User        struct {
		ID json.RawMessage `json:"id"`
	} `json:"user"`
	Session struct {
		ID      string `json:"sid"`
		Current bool   `json:"current"`
	} `json:"session"`
}

func ParseDashboardAuth(body []byte) *DashboardAuth {
	var envelope struct {
		Success bool          `json:"success"`
		Data    DashboardAuth `json:"data"`
	}
	if len(body) > ResponseBodyLimit || json.Unmarshal(body, &envelope) != nil || !envelope.Success {
		return nil
	}
	a := &envelope.Data
	if a.AccessToken == "" || strings.ContainsAny(a.AccessToken, " \t\r\n") || a.TokenType != "Bearer" || a.ExpiresAt <= 0 || a.Session.ID == "" || !a.Session.Current || a.UserID() == "" {
		return nil
	}
	return a
}

func (a *DashboardAuth) UserID() string { return decodeUserID(a.User.ID) }

// UserID accepts legacy user responses and the validated console auth bundle.
func UserID(body []byte) string {
	var env struct {
		Success bool `json:"success"`
		Data    struct {
			ID json.RawMessage `json:"id"`
		} `json:"data"`
	}
	if json.Unmarshal(body, &env) != nil || !env.Success {
		return ""
	}
	if len(env.Data.ID) != 0 {
		return decodeUserID(env.Data.ID)
	}
	if auth := ParseDashboardAuth(body); auth != nil {
		return auth.UserID()
	}
	return ""
}

func decodeUserID(raw json.RawMessage) string {
	var value string
	if json.Unmarshal(raw, &value) == nil {
		return value
	}
	var n json.Number
	if json.Unmarshal(raw, &n) == nil {
		if _, err := n.Int64(); err == nil {
			return string(n)
		}
	}
	return ""
}
