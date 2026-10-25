package browser

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"auto-check-in/internal/domain"
)

func TestPagePollingStopsWhenOperationEnds(t *testing.T) {
	if os.Getenv("CHECKIN_BROWSER_TEST") != "1" {
		t.Skip("set CHECKIN_BROWSER_TEST=1 for real Chromium integration")
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, "<title>Polling fixture</title>")
	}))
	defer server.Close()
	factory := New(Config{Executable: os.Getenv("CHECKIN_BROWSER_PATH"), TempDir: t.TempDir(), NoSandbox: os.Getenv("CHECKIN_BROWSER_NO_SANDBOX") == "true"})
	defer factory.Close()
	site := domain.Templates()[2].Site
	site.BaseURL = server.URL
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	raw, err := factory.Open(ctx, site, domain.Credentials{Method: "cookie"})
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	session := raw.(*Session)
	for _, parentTimeout := range []bool{false, true} {
		t.Run(fmt.Sprintf("parent_timeout=%v", parentTimeout), func(t *testing.T) {
			if err := session.run(ctx, cdpEvaluate("window.fixturePolls=0", nil)); err != nil {
				t.Fatal(err)
			}
			op, stop := context.WithTimeout(ctx, 5*time.Second)
			defer stop()
			timeout := 100 * time.Millisecond
			if parentTimeout {
				stop()
				op, stop = context.WithTimeout(ctx, timeout)
				defer stop()
				timeout = 5 * time.Second
			}
			err := session.pollPage(op, "(window.fixturePolls++, false)", nil, timeout)
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("unexpected polling result: %v", err)
			}
			var before, after int
			if err := session.run(ctx, cdpEvaluate("window.fixturePolls", &before)); err != nil {
				t.Fatal(err)
			}
			time.Sleep(600 * time.Millisecond)
			if err := session.run(ctx, cdpEvaluate("window.fixturePolls", &after)); err != nil {
				t.Fatal(err)
			}
			if before == 0 || after != before {
				t.Fatalf("polling outlived the operation: before=%d after=%d", before, after)
			}
		})
	}
}
