package store

import (
	"auto-check-in/internal/domain"
	"testing"
	"time"
)

func TestExecutionCooldownAndDayBoundary(t *testing.T) {
	s, _, _ := testStore(t)
	a, _ := addAccount(t, s, "cooldown")
	ctx := t.Context()
	start, end := domain.DayBounds(testNow)
	now := start.Add(12 * time.Hour)
	rev := s.Revision()
	if run, err := s.Claim(ctx, domain.ClaimOptions{Now: now}); run != nil || err != nil || rev != s.Revision() {
		t.Fatal("empty queue invalidated snapshot", err)
	}
	run, err := s.Enqueue(ctx, a.ID, "manual", now)
	if err != nil {
		t.Fatal(err)
	}
	finish(t, s, run.ID, domain.Result{Status: domain.Failed, HTTPStatus: 429, RetryAfterSeconds: 60}, now)
	if s.Revision() == rev {
		t.Fatal("missing write revision")
	}
	for _, tc := range []struct {
		at                        time.Time
		cooling, retry, attempted bool
	}{
		{now, true, false, true}, {now.Add(time.Minute), false, true, true}, {end, false, false, false},
	} {
		list, err := s.accountsAt(ctx, tc.at)
		if err != nil || len(list) != 1 {
			t.Fatal(err)
		}
		state := list[0].Execution
		if state.Cooling != tc.cooling || state.Retry != tc.retry || state.Attempted != tc.attempted || (state.Blocked != "") != tc.cooling {
			t.Fatal(tc, *state)
		}
	}
}

func TestMixedAccountsRespectTransportCapacity(t *testing.T) {
	s, _, _ := testStore(t)
	ctx := t.Context()
	site, _ := s.Site(ctx, "anyrouter")
	site.Transport = "http"
	if _, err := s.SaveSite(ctx, site); err != nil {
		t.Fatal(err)
	}
	for i, method := range []string{"linuxdo", "cookie"} {
		a := domain.Account{ID: method, SiteID: site.ID, Name: method, Enabled: true, Schedule: domain.DefaultSchedule()}
		if _, err := s.SaveAccount(ctx, a, domain.Credentials{Method: method}, testNow); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Enqueue(ctx, a.ID, "manual", testNow.Add(time.Duration(i)*time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct{ exclude, want string }{{"browser", "cookie"}, {"http", "linuxdo"}} {
		run, err := s.Claim(ctx, domain.ClaimOptions{Now: testNow.Add(time.Minute), ExcludedTransports: []string{tc.exclude}})
		if err != nil || run == nil || run.AccountID != tc.want {
			t.Fatal(run, err)
		}
	}
}
