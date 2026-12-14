package httpapi

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"auto-check-in/internal/app"
	"auto-check-in/internal/domain"
	"auto-check-in/internal/port"
)

type countedAccounts struct {
	port.Repository
	version uint64
	reads   int
	expiry  time.Time
}

func (c *countedAccounts) Revision() uint64 { return c.version }
func (c *countedAccounts) Accounts(context.Context) ([]domain.Account, error) {
	c.reads++
	return []domain.Account{{RetryNotBefore: &c.expiry}}, nil
}

func TestAccountValidatorAvoidsReadsOnlyWhileCurrent(t *testing.T) {
	repo := &countedAccounts{expiry: time.Now().Add(time.Minute)}
	a := &API{service: &app.Service{Repo: repo}}
	r := httptest.NewRequest("GET", "/accounts", nil)
	check := func(status, reads int) {
		t.Helper()
		w := httptest.NewRecorder()
		a.listAccounts(w, r)
		if w.Code != status || repo.reads != reads || w.Header().Get("ETag") == "" {
			t.Fatalf("status=%d reads=%d etag=%q", w.Code, repo.reads, w.Header().Get("ETag"))
		}
		r.Header.Set("If-None-Match", w.Header().Get("ETag"))
	}
	check(200, 1)
	check(304, 1)
	_, limit := domain.DayBounds(a.accounts.Load().from)
	if limit.After(repo.expiry) {
		limit = repo.expiry
	}
	if !a.accounts.Load().until.Equal(limit) {
		t.Fatal("validator would outlive the first time-based state change")
	}
	repo.version++
	check(304, 2)
	old := *a.accounts.Load()
	old.until = time.Now().Add(-time.Second)
	a.accounts.Store(&old)
	check(304, 3)
	old = *a.accounts.Load()
	old.from = time.Now().Add(time.Minute)
	a.accounts.Store(&old)
	check(304, 4)
	r.Header.Del("If-None-Match")
	check(200, 5)
}

func TestConditionalSnapshotsChangeWithDataAndStillRequireAuthentication(t *testing.T) {
	server, service := testAPI(t)
	ctx := context.Background()
	a, err := service.SaveAccount(ctx, "", domain.AccountInput{Name: "snapshot", SiteID: "anyrouter", Enabled: true, Schedule: domain.DefaultSchedule()})
	if err != nil {
		t.Fatal(err)
	}
	get := func(etag, token string) (int, string, int) {
		t.Helper()
		req, _ := http.NewRequest("GET", server.URL+"/api/v1/accounts", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("If-None-Match", etag)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		body, err := io.ReadAll(res.Body)
		if err != nil {
			t.Fatal(err)
		}
		if res.Header.Get("Cache-Control") != "no-store" {
			t.Fatal("snapshot became persistently cacheable")
		}
		return res.StatusCode, res.Header.Get("ETag"), len(body)
	}
	status, etag, size := get("", "test-private-token")
	if status != 200 || etag == "" || size == 0 {
		t.Fatal(status, etag, size)
	}
	if status, _, size = get("W/"+etag, "test-private-token"); status != 304 || size != 0 {
		t.Fatal("unchanged data was transferred", status, size)
	}
	if status, _, _ = get(etag, "wrong"); status != 401 {
		t.Fatal("ETag bypassed authentication", status)
	}
	_, err = service.SaveAccount(ctx, a.ID, domain.AccountInput{Name: "changed", SiteID: a.SiteID, Enabled: a.Enabled, Schedule: a.Schedule, Version: a.Version})
	if err != nil {
		t.Fatal(err)
	}
	if status, next, _ := get(etag, "test-private-token"); status != 200 || next == etag {
		t.Fatal("mutation did not invalidate snapshot", status, next)
	}
}

func TestSnapshotScopeInvalidatesUnchangedDataAtBeijingDayBoundary(t *testing.T) {
	get := func(scope, etag string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "/accounts", nil)
		r.Header.Set("If-None-Match", etag)
		w := httptest.NewRecorder()
		respondSnapshot(w, r, []domain.Account{}, scope)
		return w
	}
	first := get("2026-10-24", "")
	etag := first.Header().Get("ETag")
	if same := get("2026-10-24", etag); same.Code != 304 {
		t.Fatal(same.Code)
	}
	if next := get("2026-10-25", etag); next.Code != 200 || next.Header().Get("ETag") == etag {
		t.Fatal("daily completion view would stay stale", next.Code)
	}
}
