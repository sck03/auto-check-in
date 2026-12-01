package browser

import (
	"context"
	"net/url"
	"os"
	"testing"
	"time"

	"auto-check-in/internal/domain"
	"auto-check-in/internal/provider"
	"auto-check-in/internal/testsite"
)

func TestAnyRouterDashboardCheckInAndSessionReuse(t *testing.T) {
	if os.Getenv("CHECKIN_BROWSER_TEST") != "1" {
		t.Skip("real Chromium integration disabled")
	}
	fixture := testsite.NewDashboard()
	defer fixture.Close()
	factory := New(Config{Executable: os.Getenv("CHECKIN_BROWSER_PATH"), TempDir: t.TempDir(), NoSandbox: os.Getenv("CHECKIN_BROWSER_NO_SANDBOX") == "true"})
	defer factory.Close()
	template, _ := domain.TemplateByID("anyrouter")
	site := template.Site
	site.BaseURL = fixture.Server.URL
	base, _ := url.Parse(site.BaseURL)
	creds := domain.Credentials{Method: "cookie", APIUser: "7", Cookies: []domain.Cookie{{Name: "new_api_refresh", Value: "initial-refresh", Domain: base.Hostname(), Path: "/api/user/auth", HTTPOnly: true, SameSite: "Strict"}}}
	runner := provider.Runner{Factory: factory, Now: func() time.Time { return time.Date(2026, 12, 1, 1, 0, 0, 0, time.UTC) }}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	for _, want := range []string{domain.Succeeded, domain.AlreadyDone} {
		result, saved := runner.Execute(ctx, site, creds)
		if result.Status != want || saved == nil || saved.APIUser != "7" || saved.Token != "" {
			t.Fatalf("AnyRouter dashboard flow: %+v saved=%v", result, saved != nil)
		}
		if result.Status == domain.Succeeded && (result.Reward == nil || *result.Reward != 500) {
			t.Fatal("reward lost")
		}
		creds = *saved
	}
	if fixture.Count("POST /api/user/checkin") != 1 || fixture.Count("GET /api/user/checkin") != 2 || fixture.Count("login") != 0 || fixture.Count("refresh") != 2 {
		t.Fatal("AnyRouter did not reuse its refreshed session or repeated a check-in")
	}
	if stats := factory.Stats(); stats.Starts != 1 || stats.Active != 0 {
		t.Fatalf("browser resources not released/reused: %+v", stats)
	}
}
