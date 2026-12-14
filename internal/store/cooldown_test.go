package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"auto-check-in/internal/domain"
)

func TestRetryAfterSurvivesNextDayRestartEditsAndLogin(t *testing.T) {
	s, path, vault := testStore(t)
	a, creds := addAccount(t, s, "cooldown")
	ctx := context.Background()
	now := testNow.Add(23 * time.Hour)
	run, err := s.Enqueue(ctx, a.ID, "manual", now)
	if err != nil {
		t.Fatal(err)
	}
	finish(t, s, run.ID, domain.Result{Status: domain.Failed, Retryable: true, RetryAfterSeconds: 86400}, now)
	until := now.Add(24 * time.Hour)
	check := func() domain.Account {
		t.Helper()
		got, err := s.Account(ctx, a.ID)
		if err != nil || got.RetryNotBefore == nil || !got.RetryNotBefore.Equal(until) || got.NextRunAt == nil || got.NextRunAt.Before(until) || !got.Schedule.WithinWindow(*got.NextRunAt) {
			t.Fatalf("lost cross-day lower bound: %+v %v", got, err)
		}
		return got
	}
	a = check()
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path, vault)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	a = check()
	a.Schedule.WindowStart, a.Schedule.WindowEnd, a.Schedule.RetryUntil = "10:00", "11:00", "11:00"
	if _, err = s.SaveAccount(ctx, a, creds, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	a = check()
	login, err := s.BeginLogin(ctx, a.ID, now.Add(2*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if err = s.FinishLogin(ctx, login.ID, &creds, domain.Succeeded, "saved", now.Add(3*time.Minute)); err != nil {
		t.Fatal(err)
	}
	check()
	for _, trigger := range []string{"manual", "manual_retry", "scheduled"} {
		if _, err = s.Enqueue(ctx, a.ID, trigger, until.Add(-time.Second)); !errors.Is(err, domain.ErrRateLimited) {
			t.Fatal(trigger, err)
		}
	}
	backup, err := s.Export(ctx)
	if err != nil {
		t.Fatal(err)
	}
	dest, _, _ := testStore(t)
	if err = dest.Restore(ctx, backup); err != nil {
		t.Fatal(err)
	}
	restored, _ := dest.Account(ctx, a.ID)
	if restored.RetryNotBefore == nil || !restored.RetryNotBefore.Equal(until) || restored.NextRunAt.Before(until) {
		t.Fatal("backup lost cooldown", restored)
	}
	if _, err = s.Enqueue(ctx, a.ID, "manual", until); err != nil {
		t.Fatal("cooldown did not expire", err)
	}
}

func TestCooldownReschedulesDueWorkAndRejectsClockRollback(t *testing.T) {
	s, _, _ := testStore(t)
	a, _ := addAccount(t, s, "cooldown")
	ctx := context.Background()
	run, _ := s.Enqueue(ctx, a.ID, "manual", testNow)
	finish(t, s, run.ID, domain.Result{Status: domain.Failed, Retryable: true, RetryAfterSeconds: 86400}, testNow)
	until := testNow.Add(24 * time.Hour)
	if _, err := s.db.Exec("UPDATE accounts SET next_run_at=? WHERE id=?", millis(testNow), a.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Enqueue(ctx, a.ID, "scheduled", testNow.Add(time.Second)); !errors.Is(err, domain.ErrRateLimited) {
		t.Fatal(err)
	}
	if due, err := s.DueAccounts(ctx, testNow.Add(time.Second)); err != nil || len(due) != 0 {
		t.Fatal("cooldown caused a scheduler spin", due, err)
	}
	queued, err := s.Enqueue(ctx, a.ID, "manual", until)
	if err != nil {
		t.Fatal(err)
	}
	claimed, err := s.Claim(ctx, domain.ClaimOptions{AllowScheduled: true, Now: until.Add(-time.Second)})
	if err != nil || claimed != nil {
		t.Fatal("clock rollback bypassed cooldown", claimed, err)
	}
	if s.QueueRevision() == 0 {
		t.Fatal("implicit reschedule did not notify the engine")
	}
	got, _ := getRun(ctx, s.db, queued.ID)
	if got.Status != domain.Cancelled || got.StartedAt != nil || got.Result.Evidence != "rate_limit_deferred" {
		t.Fatal(got)
	}
}
