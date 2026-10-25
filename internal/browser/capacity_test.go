package browser

import (
	"context"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"auto-check-in/internal/domain"
	"auto-check-in/internal/testsite"
)

func TestTransportReservationsAreAtomicAndReleasedOnce(t *testing.T) {
	factory := New(Config{})
	defer factory.Close()
	capacity := factory.Capacity()
	if len(capacity.LimitedTransports) != 1 || capacity.LimitedTransports[0] != "browser" {
		t.Fatal("browser did not advertise its admission limit")
	}
	first, ok := factory.TryReserveTransport("browser")
	if !ok {
		t.Fatal("first reservation failed")
	}
	second, ok := factory.TryReserveTransport("browser")
	if !ok {
		t.Fatal("second reservation failed")
	}
	if lease, ok := factory.TryReserveTransport("browser"); ok || lease != nil {
		t.Fatal("reservation exceeded browser capacity")
	}
	first.Bind(context.Background())
	blocked := factory.Capacity()
	var released sync.WaitGroup
	for range 8 {
		released.Go(first.Release)
	}
	released.Wait()
	select {
	case <-blocked.Changed:
	default:
		t.Fatal("reservation release did not notify queued tasks")
	}
	if len(factory.slots) != 1 {
		t.Fatal("repeated release changed another reservation")
	}
	second.Release()
	if len(factory.slots) != 0 {
		t.Fatal("unused reservations retained browser slots")
	}
	factory.Close()
	if lease, ok := factory.TryReserveTransport("browser"); ok || lease != nil {
		t.Fatal("closed factory accepted a reservation")
	}
}

func TestReservationBroadcastsOnlyAfterBinding(t *testing.T) {
	for _, bind := range []bool{false, true} {
		t.Run(fmt.Sprintf("bound=%v", bind), func(t *testing.T) {
			factory := New(Config{})
			defer factory.Close()
			capacity := factory.Capacity()
			lease, ok := factory.TryReserveTransport("browser")
			if !ok {
				t.Fatal("reservation failed")
			}
			select {
			case <-capacity.Changed:
				t.Fatal("temporary reservation woke idle claimants")
			default:
			}
			if bind {
				lease.Bind(context.Background())
			}
			lease.Release()
			notified := false
			select {
			case <-capacity.Changed:
				notified = true
			default:
			}
			if notified != bind {
				t.Fatalf("availability notification: bound=%v notified=%v", bind, notified)
			}
			if len(factory.slots) != 0 {
				t.Fatal("unused reservation retained a slot")
			}
		})
	}
}

func TestBoundReservationAdmitsSessionWithoutAnotherSlot(t *testing.T) {
	if os.Getenv("CHECKIN_BROWSER_TEST") != "1" {
		t.Skip("set CHECKIN_BROWSER_TEST=1 for real Chromium integration")
	}
	fixture := testsite.New()
	defer fixture.Close()
	factory := New(Config{Executable: os.Getenv("CHECKIN_BROWSER_PATH"), TempDir: t.TempDir(), NoSandbox: os.Getenv("CHECKIN_BROWSER_NO_SANDBOX") == "true"})
	defer factory.Close()
	first, ok := factory.TryReserveTransport("browser")
	if !ok {
		t.Fatal("first reservation failed")
	}
	defer first.Release()
	second, ok := factory.TryReserveTransport("browser")
	if !ok {
		t.Fatal("second reservation failed")
	}
	defer second.Release()
	site := domain.Templates()[2].Site
	site.BaseURL = fixture.Server.URL
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	session, err := factory.Open(first.Bind(ctx), site, domain.Credentials{Method: "cookie"})
	if err != nil {
		t.Fatalf("reserved task waited for a second slot: %v", err)
	}
	session.Close()
	first.Release()
	if len(factory.slots) != 1 {
		t.Fatal("session and executor release were not idempotent")
	}
	second.Release()
	if len(factory.slots) != 0 {
		t.Fatal("closed session retained its reservation")
	}
}
