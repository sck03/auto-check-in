package app

import (
	"context"
	"os"
	"testing"
	"time"

	"auto-check-in/internal/browser"
	"auto-check-in/internal/domain"
	"auto-check-in/internal/provider"
	"auto-check-in/internal/testsite"
)

func TestSaveModernNewAPILoginAndExecute(t *testing.T) {
	if os.Getenv("CHECKIN_BROWSER_TEST") != "1" {
		t.Skip("real Chromium integration disabled")
	}
	fixture := testsite.NewDashboard()
	defer fixture.Close()
	factory := browser.New(browser.Config{Executable: os.Getenv("CHECKIN_BROWSER_PATH"), TempDir: t.TempDir(), NoSandbox: os.Getenv("CHECKIN_BROWSER_NO_SANDBOX") == "true"})
	defer factory.Close()
	service, _ := loginService(t, factory)
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	template, _ := domain.TemplateByID("newapi")
	site := template.Site
	site.ID, site.TemplateID, site.BaseURL, site.Transport = "modern-fixture", "newapi", fixture.Server.URL, "browser"
	site, err := service.Repo.SaveSite(ctx, site)
	if err != nil {
		t.Fatal(err)
	}
	account, err := service.Repo.SaveAccount(ctx, domain.Account{Name: "modern", SiteID: site.ID, Schedule: domain.DefaultSchedule()}, domain.Credentials{Method: "linuxdo", APIUser: "7"}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	info, err := service.StartLogin(ctx, account.ID)
	if err != nil {
		t.Fatal(err)
	}
	for fixture.Count("login") == 0 {
		select {
		case <-ctx.Done():
			t.Fatal("OAuth entry did not finish")
		case <-time.After(20 * time.Millisecond):
		}
	}
	if err = service.SaveLogin(ctx, info.ID); err != nil {
		t.Fatalf("save modern login: %v", err)
	}
	saved, err := service.Repo.Credentials(ctx, account.ID)
	if err != nil || saved.APIUser != "7" || saved.Token != "" || len(saved.Storage[site.BaseURL]) != 0 || len(saved.Cookies) != 1 {
		t.Fatalf("modern session not saved correctly: %v", err)
	}
	if saved.Cookies[0].Name != "new_api_refresh" || saved.Cookies[0].Path != "/api/user/auth" || !saved.Cookies[0].HTTPOnly {
		t.Fatal("refresh cookie metadata lost")
	}
	if _, err = service.LoginInfo(info.ID); err == nil {
		t.Fatal("saved browser session was not closed")
	}
	result, updated := (&provider.Runner{Factory: factory}).Execute(ctx, site, saved)
	if !result.Complete() || updated == nil || fixture.Count("login") != 1 || fixture.Count("POST /api/user/checkin") != 1 {
		t.Fatalf("restored session failed: %+v", result)
	}
}
