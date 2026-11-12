package transport

import (
	"strings"
	"testing"
)

func TestUserIdentityEnvelopes(t *testing.T) {
	bundle := `{"success":true,"data":{"access_token":"fixture-access","token_type":"Bearer","access_expires_at":2000000000,"session":{"sid":"fixture","current":true},"user":{"id":7}}}`
	for _, tc := range []struct{ body, want string }{
		{`{"success":true,"data":{"id":7}}`, "7"},
		{`{"success":true,"data":{"id":"legacy-user"}}`, "legacy-user"},
		{bundle, "7"},
		{strings.Replace(bundle, `"success":true`, `"success":false`, 1), ""},
		{strings.Replace(bundle, `"current":true`, `"current":false`, 1), ""},
		{strings.Replace(bundle, `"Bearer"`, `"Basic"`, 1), ""},
		{strings.Replace(bundle, `"fixture-access"`, `"bad\r\ntoken"`, 1), ""},
		{strings.Replace(bundle, `"id":7`, `"id":{}`, 1), ""},
		{`{"success":true,"data":{"user":{"id":7}}}`, ""},
		{`{"success":true,"data":{"id":null}}`, ""},
	} {
		if got := UserID([]byte(tc.body)); got != tc.want {
			t.Fatalf("identity=%q want %q", got, tc.want)
		}
	}
}
