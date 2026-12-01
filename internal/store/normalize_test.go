package store

import (
	"context"
	"reflect"
	"testing"
	"time"

	"auto-check-in/internal/domain"
)

func TestLegacyAnyRouterUpgradeAndRestore(t *testing.T) {
	for _, custom := range []bool{false, true} {
		s, path, vault := testStore(t)
		ctx := context.Background()
		account, creds := addAccount(t, s, "upgrade")
		site, _ := s.Site(ctx, account.SiteID)
		site.CheckInPath = ""
		if custom {
			site.CheckInPath = "/custom/daily"
		}
		if _, err := s.db.Exec("UPDATE sites SET config=? WHERE id=?", jsonText(site), site.ID); err != nil {
			t.Fatal(err)
		}
		backup, err := s.Export(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if err = s.Close(); err != nil {
			t.Fatal(err)
		}
		reopened, err := Open(path, vault)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { reopened.Close() })
		want := site
		if !custom {
			want.CheckInPath = "/api/user/checkin"
			want.Version++
		}
		got, err := reopened.Site(ctx, site.ID)
		if err != nil || got != want {
			t.Fatalf("migration: got=%+v want=%+v err=%v", got, want, err)
		}
		if err = reopened.normalizeSites(); err != nil {
			t.Fatal(err)
		}
		again, _ := reopened.Site(ctx, site.ID)
		if again != got {
			t.Fatal("migration is not idempotent")
		}
		savedAccount, _ := reopened.Account(ctx, account.ID)
		savedCreds, _ := reopened.Credentials(ctx, account.ID)
		if !reflect.DeepEqual(savedAccount, account) || !reflect.DeepEqual(savedCreds, creds) {
			t.Fatal("migration changed account data")
		}
		dest, _, _ := testStore(t)
		if err = dest.Restore(ctx, backup); err != nil {
			t.Fatal(err)
		}
		restored, _ := dest.Site(ctx, site.ID)
		want.Version = site.Version
		if restored != want {
			t.Fatalf("legacy backup not upgraded: %+v", restored)
		}
	}
}

func TestSiteNormalizationRollsBackTogether(t *testing.T) {
	s, _, _ := testStore(t)
	ctx := context.Background()
	for _, id := range []string{"anyrouter", "agentrouter"} {
		site, _ := s.Site(ctx, id)
		site.BaseURL += ":443"
		if _, err := s.db.Exec("UPDATE sites SET config=? WHERE id=?", jsonText(site), id); err != nil {
			t.Fatal(err)
		}
	}
	before, _ := s.Sites(ctx)
	if _, err := s.db.Exec(`CREATE TRIGGER reject_normalize BEFORE UPDATE ON sites WHEN OLD.id='anyrouter' BEGIN SELECT RAISE(ABORT, 'fixture failure'); END`); err != nil {
		t.Fatal(err)
	}
	if err := s.normalizeSites(); err == nil {
		t.Fatal("expected migration failure")
	}
	after, _ := s.Sites(ctx)
	if !reflect.DeepEqual(before, after) {
		t.Fatal("failed migration left partial updates")
	}
}

func TestNormalizedDefaultSitesRemainRestorable(t *testing.T) {
	s, _, _ := testStore(t)
	ctx := context.Background()
	site, _ := s.Site(ctx, "anyrouter")
	site.CheckInPath = ""
	if _, err := s.db.Exec("UPDATE sites SET config=? WHERE id=?", jsonText(site), site.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.normalizeSites(); err != nil {
		t.Fatal(err)
	}
	backup := domain.Backup{Version: domain.BackupVersion, Settings: domain.DefaultSettings()}
	if err := s.Restore(ctx, backup); err != nil {
		t.Fatal("upgraded default was treated as custom data", err)
	}
}

func TestLegacyVisitDoesNotBlockActualCheckIn(t *testing.T) {
	for _, evidence := range []string{"authenticated_visit", "provider_acknowledgement", "status_api"} {
		t.Run(evidence, func(t *testing.T) {
			s, _, _ := testStore(t)
			ctx := context.Background()
			a, _ := addAccount(t, s, "legacy-result")
			run, err := s.Enqueue(ctx, a.ID, "manual", testNow)
			if err != nil {
				t.Fatal(err)
			}
			finish(t, s, run.ID, domain.Result{Status: domain.Succeeded, Evidence: evidence}, testNow)
			backup, err := s.Export(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if err = s.normalizeSites(); err != nil {
				t.Fatal(err)
			}
			dest, _, _ := testStore(t)
			if err = dest.Restore(ctx, backup); err != nil {
				t.Fatal(err)
			}
			for _, repo := range []*Store{s, dest} {
				account, _ := repo.Account(ctx, a.ID)
				history, _ := repo.Run(ctx, run.ID)
				if history.Result.Evidence != evidence || history.Status != domain.Succeeded {
					t.Fatal("historical evidence changed")
				}
				_, err = repo.Enqueue(ctx, a.ID, "manual", testNow.Add(time.Minute))
				if evidence == "authenticated_visit" {
					if account.LastSuccessAt != nil || account.LastStatus != "ready" || err != nil {
						t.Fatalf("legacy visit still blocks real check-in: %+v %v", account, err)
					}
				} else if account.LastSuccessAt == nil || err != domain.ErrCooldown {
					t.Fatalf("real completion was forgotten: %+v %v", account, err)
				}
			}
		})
	}
}

func TestLegacyVisitUpgradePreservesPauseAndCooldown(t *testing.T) {
	s, _, _ := testStore(t)
	ctx := context.Background()
	a, _ := addAccount(t, s, "paused-legacy")
	run, err := s.Enqueue(ctx, a.ID, "manual", testNow)
	if err != nil {
		t.Fatal(err)
	}
	finish(t, s, run.ID, domain.Result{Status: domain.Succeeded, Evidence: "authenticated_visit"}, testNow)
	until := testNow.Add(24 * time.Hour)
	if _, err = s.db.Exec("UPDATE accounts SET last_status=?,last_message='keep',last_run_at=?,next_run_at=0,retry_not_before=? WHERE id=?", domain.Unverified, millis(testNow.Add(time.Minute)), millis(until), a.ID); err != nil {
		t.Fatal(err)
	}
	if err = s.normalizeSites(); err != nil {
		t.Fatal(err)
	}
	saved, _ := s.Account(ctx, a.ID)
	if saved.LastSuccessAt != nil || saved.LastStatus != domain.Unverified || saved.LastMessage != "keep" || saved.NextRunAt != nil || saved.RetryNotBefore == nil || !saved.RetryNotBefore.Equal(until) {
		t.Fatalf("upgrade lost pause/cooldown: %+v", saved)
	}
}
