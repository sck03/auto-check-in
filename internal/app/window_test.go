package app

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"
)

func TestTimeChangesCancelActiveWindowsAndReleaseRegistration(t *testing.T) {
	for _, direction := range []time.Duration{-time.Hour, time.Hour} {
		t.Run(direction.String(), func(t *testing.T) {
			now := time.Now()
			engine := NewEngine(nil, nil)
			engine.now = func() time.Time { return now }
			ctx, stop := engine.watchWindow(context.Background(), now.Add(-time.Minute), now.Add(time.Minute))
			wake := engine.scheduleWake
			now = now.Add(direction)
			engine.TimeChanged()
			if !errors.Is(context.Cause(ctx), errWindowChanged) {
				t.Fatalf("clock change did not stop active work: %v", context.Cause(ctx))
			}
			select {
			case <-wake:
			default:
				t.Fatal("clock change did not recheck queued plans")
			}
			stop()
			if len(engine.windows) != 0 {
				t.Fatal("completed window retained its cancellation closure")
			}
		})
	}
}

func TestClockJumpInsideWindowShortensRemainingWait(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		base := time.Now()
		offset := time.Duration(0)
		engine := NewEngine(nil, nil)
		engine.now = func() time.Time { return time.Now().Add(offset) }
		ctx, stop := engine.watchWindow(context.Background(), base.Add(-time.Minute), base.Add(time.Hour))
		defer stop()
		offset = 59 * time.Minute
		engine.TimeChanged()
		time.Sleep(59 * time.Second)
		synctest.Wait()
		if ctx.Err() != nil {
			t.Fatal("task was cancelled before its new wall-clock cutoff")
		}
		time.Sleep(time.Second)
		synctest.Wait()
		if !errors.Is(context.Cause(ctx), errWindowChanged) {
			t.Fatal("task retained its pre-change cutoff")
		}
	})
}
