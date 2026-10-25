package app

import (
	"bytes"
	"context"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"auto-check-in/internal/domain"
	"auto-check-in/internal/port"
	"auto-check-in/internal/security"
	"auto-check-in/internal/store"
)

type reservingExecutor struct {
	mu       sync.Mutex
	reserved int
	wake     chan struct{}
	started  chan string
	release  chan struct{}
}

type testPermit struct {
	once  sync.Once
	bound atomic.Bool
	exec  *reservingExecutor
}

func (p *testPermit) Bind(ctx context.Context) context.Context {
	p.bound.Store(true)
	return ctx
}
func (p *testPermit) Release() {
	p.once.Do(func() {
		p.exec.mu.Lock()
		p.exec.reserved--
		if p.bound.Load() {
			close(p.exec.wake)
			p.exec.wake = make(chan struct{})
		}
		p.exec.mu.Unlock()
	})
}
func (e *reservingExecutor) Capacity() port.Capacity {
	e.mu.Lock()
	defer e.mu.Unlock()
	capacity := port.Capacity{LimitedTransports: []string{"browser"}, Changed: e.wake}
	if e.reserved == 2 {
		capacity.BlockedTransports = []string{"browser"}
	}
	return capacity
}
func (e *reservingExecutor) TryReserveTransport(_ string) (port.TransportReservation, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.reserved == 2 {
		return nil, false
	}
	e.reserved++
	return &testPermit{exec: e}, true
}
func (e *reservingExecutor) Execute(ctx context.Context, site domain.Site, _ domain.Credentials) (domain.Result, *domain.Credentials) {
	e.started <- site.ID
	if site.Transport == "browser" {
		select {
		case <-e.release:
		case <-ctx.Done():
		}
	}
	return domain.Result{Status: domain.Succeeded}, nil
}

func TestReservationsKeepExcessBrowserWorkQueuedAndStartHTTP(t *testing.T) {
	vault, _ := security.NewVault(bytes.Repeat([]byte{8}, 32))
	repo, err := store.Open(filepath.Join(t.TempDir(), "admission.db"), vault)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	settings, _ := repo.Settings(ctx)
	settings.Concurrency, settings.SiteGapSeconds, settings.SchedulerEnabled = 4, 0, false
	if _, err = repo.SaveSettings(ctx, settings); err != nil {
		t.Fatal(err)
	}
	for i, id := range []string{"b1", "b2", "b3", "b4", "http"} {
		site := domain.Templates()[2].Site
		site.ID, site.Version, site.BaseURL = id, 0, "https://"+id+".invalid"
		if id != "http" {
			site.Transport = "browser"
		}
		if _, err = repo.SaveSite(ctx, site); err != nil {
			t.Fatal(err)
		}
		if _, err = repo.SaveAccount(ctx, domain.Account{ID: id, SiteID: id, Name: id, Enabled: true, Schedule: domain.DefaultSchedule()}, domain.Credentials{Method: "cookie"}, time.Now()); err != nil {
			t.Fatal(err)
		}
		if _, err = repo.Enqueue(ctx, id, "manual", time.Now().Add(time.Duration(i)*time.Millisecond)); err != nil {
			t.Fatal(err)
		}
	}
	executor := &reservingExecutor{wake: make(chan struct{}), started: make(chan string, 5), release: make(chan struct{})}
	engine := NewEngine(repo, executor)
	engine.Start(ctx)
	defer func() { cancel(); engine.Wait() }()
	httpStarted := false
	for range 3 {
		select {
		case id := <-executor.started:
			httpStarted = httpStarted || id == "http"
		case <-ctx.Done():
			t.Fatal("HTTP was starved by browser reservations")
		}
	}
	if !httpStarted {
		t.Fatal("all worker slots were occupied by browser tasks")
	}
	for _, id := range []string{"b3", "b4"} {
		account, err := repo.Account(ctx, id)
		if err != nil || account.ActiveStatus != domain.Queued {
			t.Fatalf("excess browser task started before its permit: %s %+v %v", id, account, err)
		}
	}
	close(executor.release)
	for range 2 {
		select {
		case <-executor.started:
		case <-ctx.Done():
			t.Fatal("returned permit did not resume queued work")
		}
	}
}

func TestUnusedReservationsDoNotCreateIdlePolling(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		repo := &sleepingRepository{next: time.Now().Add(48 * time.Hour)}
		executor := &reservingExecutor{wake: make(chan struct{})}
		engine := NewEngine(repo, executor)
		engine.Start(ctx)
		synctest.Wait()
		before := repo.counts()
		time.Sleep(10 * time.Minute)
		synctest.Wait()
		if got := repo.counts(); got != before {
			t.Fatalf("unused permit caused idle queries: before=%v after=%v", before, got)
		}
		cancel()
		engine.Wait()
		executor.mu.Lock()
		defer executor.mu.Unlock()
		if executor.reserved != 0 {
			t.Fatal("unused reservation leaked")
		}
	})
}
