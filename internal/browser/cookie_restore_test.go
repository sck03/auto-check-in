package browser

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"auto-check-in/internal/domain"
	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/chromedp"
)

func TestOAuthCookieHostScopeSurvivesRestore(t *testing.T) {
	if os.Getenv("CHECKIN_BROWSER_TEST") != "1" {
		t.Skip("real Chromium integration disabled")
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "<title>Cookie scope fixture</title>") }))
	defer server.Close()
	factory := New(Config{Executable: os.Getenv("CHECKIN_BROWSER_PATH"), TempDir: t.TempDir(), NoSandbox: os.Getenv("CHECKIN_BROWSER_NO_SANDBOX") == "true"})
	defer factory.Close()
	site := domain.Templates()[2].Site
	site.BaseURL = server.URL
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	session, err := factory.Open(ctx, site, domain.Credentials{Method: "linuxdo"})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	driver := session.(*Session)
	_, err = cdp.Call(ctx, chromedp.FromContext(driver.ctx).Target, network.SetCookies, network.SetCookiesParams{Cookies: []*network.CookieParam{
		{Name: "_t", Value: "fixture-host-cookie", URL: "https://linux.do/", Path: "/", Secure: true, HTTPOnly: true},
		{Name: "shared-fixture", Value: "fixture-domain-cookie", Domain: ".linux.do", Path: "/", Secure: true},
	}})
	if err != nil {
		t.Fatal(err)
	}
	saved, err := session.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	session.Close()
	restored, err := factory.Open(ctx, site, saved)
	if err != nil {
		t.Fatal(err)
	}
	defer restored.Close()
	result, err := cdp.Call(ctx, chromedp.FromContext(restored.(*Session).ctx).Target, network.GetCookies, network.GetCookiesParams{URLs: []string{"https://linux.do/", "https://connect.linux.do/"}})
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]string{}
	for _, cookie := range result.Cookies {
		seen[cookie.Name] = cookie.Domain
	}
	if seen["_t"] != "linux.do" || seen["shared-fixture"] != ".linux.do" {
		t.Fatalf("OAuth cookie host scope changed on restore: %v", seen)
	}
}
