package app

import (
	"context"
	"errors"
	"time"
)

var errWindowChanged = errors.New("system clock moved outside the automatic execution window")

type executionWindow struct {
	start, end time.Time
	cancel     context.CancelCauseFunc
	timer      *time.Timer
}

func (e *Engine) currentTime() time.Time {
	if e.now != nil {
		return e.now()
	}
	return time.Now()
}

// TimeChanged rechecks active operations as well as queued plans. Go deadline
// timers measure elapsed time and do not automatically follow wall-clock jumps.
// A shortened window never extends the configured task timeout.
func (e *Engine) TimeChanged() {
	e.windowMu.Lock()
	now := e.currentTime()
	for window := range e.windows {
		e.checkWindow(window, now)
	}
	e.windowMu.Unlock()
	e.Notify()
}

// windowMu is held by the caller.
func (e *Engine) checkWindow(window *executionWindow, now time.Time) {
	if window.timer != nil {
		window.timer.Stop()
		window.timer = nil
	}
	if now.Before(window.start) || !now.Before(window.end) {
		window.cancel(errWindowChanged)
		return
	}
	var timer *time.Timer
	timer = time.AfterFunc(window.end.Sub(now), func() {
		e.windowMu.Lock()
		defer e.windowMu.Unlock()
		if _, active := e.windows[window]; !active || window.timer != timer {
			return
		}
		// Stop cannot retract a callback that already started. Only the current
		// timer may act, and it rechecks wall time after a concurrent correction.
		e.checkWindow(window, e.currentTime())
	})
	window.timer = timer
}

func (e *Engine) watchWindow(ctx context.Context, start, end time.Time) (context.Context, func()) {
	ctx, cancel := context.WithCancelCause(ctx)
	window := &executionWindow{start: start, end: end, cancel: cancel}
	e.windowMu.Lock()
	if e.windows == nil {
		e.windows = make(map[*executionWindow]struct{})
	}
	e.windows[window] = struct{}{}
	// Close the race between the initial time check and registration.
	now := e.currentTime()
	if now.Before(start) || !now.Before(end) {
		cancel(errWindowChanged)
	}
	e.windowMu.Unlock()
	return ctx, func() {
		e.windowMu.Lock()
		delete(e.windows, window)
		if window.timer != nil {
			window.timer.Stop()
		}
		e.windowMu.Unlock()
		cancel(nil)
	}
}
