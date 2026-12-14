package store

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"auto-check-in/internal/domain"
)

func TestAccountListKeepsOneRowAndMatchingActiveRun(t *testing.T) {
	s, _, _ := testStore(t)
	ctx := context.Background()
	for _, id := range []string{"idle", "done", "running", "queued", "login"} {
		addAccount(t, s, id)
	}
	done, _ := s.Enqueue(ctx, "done", "manual", testNow)
	finish(t, s, done.ID, domain.Result{Status: domain.Succeeded}, testNow)
	running, _ := s.Enqueue(ctx, "running", "manual", testNow)
	if run, err := s.Claim(ctx, domain.ClaimOptions{AllowScheduled: true, Now: testNow}); err != nil || run == nil || run.ID != running.ID {
		t.Fatal("could not start fixture task", err)
	}
	queued, _ := s.Enqueue(ctx, "queued", "manual", testNow)
	login, _ := s.BeginLogin(ctx, "login", testNow)
	want := map[string][2]string{
		"idle": {}, "done": {}, "running": {running.ID, domain.Running},
		"queued": {queued.ID, domain.Queued}, "login": {login.ID, domain.WaitingUser},
	}
	accounts, err := s.Accounts(ctx)
	if err != nil || len(accounts) != len(want) {
		t.Fatalf("history duplicated or hid accounts: %d, %v", len(accounts), err)
	}
	for _, account := range accounts {
		if [2]string{account.ActiveRunID, account.ActiveStatus} != want[account.ID] {
			t.Fatalf("wrong active task for %s: %+v", account.ID, account)
		}
		delete(want, account.ID)
	}
	if len(want) != 0 {
		t.Fatal("account missing from list", want)
	}
}

func BenchmarkAccountList(b *testing.B) {
	for _, count := range []int{300, domain.MaxAccounts} {
		b.Run(fmt.Sprintf("%d_accounts_15000_runs", count), func(b *testing.B) {
			s := accountListBenchmarkStore(b, count)
			for _, encode := range []bool{false, true} {
				name := "query"
				if encode {
					name = "query_json_etag"
				}
				b.Run(name, func(b *testing.B) {
					b.ReportAllocs()
					var responseBytes int
					for b.Loop() {
						accounts, err := s.Accounts(context.Background())
						if err != nil || len(accounts) != count {
							b.Fatalf("list failed: %d, %v", len(accounts), err)
						}
						if encode {
							body, err := json.Marshal(accounts)
							if err != nil {
								b.Fatal(err)
							}
							_ = sha256.Sum256(body)
							responseBytes = len(body)
						}
					}
					if encode {
						b.ReportMetric(float64(responseBytes)/(1<<20), "response-MiB")
					}
				})
			}
		})
	}
}

func accountListBenchmarkStore(b *testing.B, count int) *Store {
	b.Helper()
	s, _, _ := testStore(b)
	tx, err := s.db.Begin()
	if err != nil {
		b.Fatal(err)
	}
	defer tx.Rollback()
	statement, err := tx.Prepare(`INSERT INTO accounts(id,site_id,name,enabled,schedule,auth,secret,identity,version,created_at,updated_at,next_run_at) VALUES(?,'anyrouter',?,1,?,?,?,?,1,?,?,?)`)
	if err != nil {
		b.Fatal(err)
	}
	defer statement.Close()
	schedule := domain.DefaultSchedule()
	for i := 0; i < count; i++ {
		id := fmt.Sprint(i)
		credentials := domain.Credentials{Method: "cookie", APIUser: id, CookieHeader: "session=private-" + id}
		sealed, err := s.sealCredentials(credentials, id)
		if err != nil {
			b.Fatal(err)
		}
		if _, err = statement.Exec(id, id, jsonText(schedule), jsonText(credentials.Summary()), sealed, identity(credentials), millis(testNow.Add(-time.Hour)), millis(testNow.Add(-time.Hour)), millis(schedule.Next(testNow.Add(-time.Hour), id, false))); err != nil {
			b.Fatal(err)
		}
	}
	// Preserve the original 300-account/15000-record workload; the larger
	// account case keeps the same history so growth reflects list size.
	for i := 0; i < 300; i++ {
		for j := 0; j < 50; j++ {
			finished := testNow.Add(-time.Duration(j+1) * 24 * time.Hour)
			run := domain.Run{ID: fmt.Sprintf("%d-%d", i, j), AccountID: fmt.Sprint(i), Action: "checkin", Status: domain.Succeeded, CreatedAt: finished, StartedAt: &finished, FinishedAt: &finished}
			if err = insertRun(context.Background(), tx, run); err != nil {
				b.Fatal(err)
			}
		}
	}
	if err = tx.Commit(); err != nil {
		b.Fatal(err)
	}
	return s
}

func BenchmarkAccountMetadataUpdateLargeSession(b *testing.B) {
	s, _, _ := testStore(b)
	ctx := context.Background()
	a, c := addAccount(b, s, "large-session")
	c.Storage = map[string]map[string]string{"https://anyrouter.top": {"cache": strings.Repeat("x", domain.MaxSessionBytes-1024)}}
	var err error
	a, err = s.SaveAccount(ctx, a, c, testNow)
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		a.Enabled = !a.Enabled
		a, err = s.ApplyAccount(ctx, a, nil, testNow)
		if err != nil {
			b.Fatal(err)
		}
	}
}

func TestMetadataEditKeepsCiphertextAndCredentialChangeReplacesIt(t *testing.T) {
	s, _, _ := testStore(t)
	a, c := addAccount(t, s, "stable-secret")
	ctx := context.Background()
	readSecret := func() []byte {
		t.Helper()
		var sealed []byte
		if err := s.db.QueryRowContext(ctx, "SELECT secret FROM accounts WHERE id=?", a.ID).Scan(&sealed); err != nil {
			t.Fatal(err)
		}
		return sealed
	}
	before := readSecret()
	a.Name, a.Enabled = "renamed", false
	var err error
	a, err = s.ApplyAccount(ctx, a, nil, testNow)
	if err != nil || !bytes.Equal(before, readSecret()) {
		t.Fatal("metadata edit re-encrypted unchanged credentials", err)
	}
	c.CookieHeader = "session=replaced"
	if _, err = s.SaveAccount(ctx, a, c, testNow); err != nil || bytes.Equal(before, readSecret()) {
		t.Fatal("credential update did not replace encrypted data", err)
	}
	stored, err := s.Credentials(ctx, a.ID)
	if err != nil || stored.CookieHeader != c.CookieHeader {
		t.Fatal("updated credentials were lost", stored, err)
	}
}
