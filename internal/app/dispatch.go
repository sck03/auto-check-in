package app

import (
	"context"
	"slices"
	"time"

	"auto-check-in/internal/domain"
	"auto-check-in/internal/port"
)

type originState struct {
	busy bool
	next time.Time
}

type claimedTask struct {
	run         *domain.Run
	origin      string
	reservation port.TransportReservation
	blocked     []string
	next        time.Time
}

// Reserve scarce transports before changing a queued task to running. Unused
// permits are returned before waiting; only the selected transport is carried
// into the driver. The optional contract keeps unconstrained executors simple.
func (e *Engine) reserve(capacity port.Capacity) (map[string]port.TransportReservation, []string) {
	blocked := slices.Clone(capacity.BlockedTransports)
	permits := map[string]port.TransportReservation{}
	if source, ok := e.executor.(port.TransportReserver); ok {
		for _, transport := range capacity.LimitedTransports {
			permit, available := source.TryReserveTransport(transport)
			if available && permit != nil {
				permits[transport] = permit
				blocked = slices.DeleteFunc(blocked, func(value string) bool { return value == transport })
			} else if !slices.Contains(blocked, transport) {
				blocked = append(blocked, transport)
			}
		}
	}
	return permits, blocked
}

// Claim and origin reservation are serialized; waiting work stays queued and
// available worker slots can serve other origins. No storage mutex spans I/O
// to a remote site, and idle workers wait on notifications or the nearest gap.
func (e *Engine) claim(ctx context.Context, settings domain.Settings, capacity port.Capacity) (task claimedTask, err error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	permits, blocked := e.reserve(capacity)
	task.blocked = blocked
	defer func() {
		for _, permit := range permits {
			permit.Release()
		}
	}()
	now := time.Now().UTC()
	var excluded []string
	for origin, state := range e.gates {
		if !state.busy && !state.next.After(now) {
			delete(e.gates, origin)
			continue
		}
		excluded = append(excluded, origin)
		if !state.busy && (task.next.IsZero() || state.next.Before(task.next)) {
			task.next = state.next
		}
	}
	var revision uint64
	changes, observesChanges := e.repo.(port.QueueRevisionSource)
	if observesChanges {
		revision = changes.QueueRevision()
	}
	task.run, err = e.repo.Claim(ctx, domain.ClaimOptions{AllowScheduled: settings.SchedulerEnabled, Now: now, ExcludedOrigins: excluded, ExcludedTransports: blocked})
	if observesChanges && changes.QueueRevision() != revision {
		e.Notify()
	}
	if err != nil || task.run == nil {
		return task, err
	}
	a, err := e.repo.Account(ctx, task.run.AccountID)
	if err != nil {
		return task, err
	}
	site, err := e.repo.Site(ctx, a.SiteID)
	if err != nil {
		return task, err
	}
	e.gates[site.BaseURL] = originState{busy: true}
	task.origin = site.BaseURL
	site = site.ForAccount(a.Auth.Method)
	task.reservation = permits[site.Transport]
	delete(permits, site.Transport)
	return task, nil
}

func (e *Engine) releaseOrigin(origin string, gapSeconds int) {
	e.mu.Lock()
	if origin != "" {
		e.gates[origin] = originState{next: time.Now().Add(time.Duration(gapSeconds) * time.Second)}
	}
	e.mu.Unlock()
	e.Notify()
}

func (e *Engine) executeClaim(ctx context.Context, task claimedTask, settings domain.Settings) {
	if task.reservation != nil {
		ctx = task.reservation.Bind(ctx)
		defer task.reservation.Release()
	}
	e.execute(ctx, *task.run, settings, func() {
		if task.reservation != nil {
			task.reservation.Release()
		}
		e.releaseOrigin(task.origin, settings.SiteGapSeconds)
	})
}
