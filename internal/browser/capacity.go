package browser

import (
	"context"
	"sync"

	"auto-check-in/internal/port"
)

// Capacity reports admission pressure without starting a browser. The broadcast
// is captured with the snapshot so workers cannot miss a released slot.
func (f *Factory) Capacity() port.Capacity {
	f.slotMu.Lock()
	defer f.slotMu.Unlock()
	result := port.Capacity{Changed: f.slotWake, LimitedTransports: []string{"browser"}}
	if len(f.slots) == cap(f.slots) {
		result.BlockedTransports = []string{"browser"}
	}
	return result
}

type reservationContextKey struct{}

type slotReservation struct {
	factory                  *Factory
	mu                       sync.Mutex
	bound, claimed, released bool
}

func (r *slotReservation) Bind(ctx context.Context) context.Context {
	r.mu.Lock()
	r.bound = true
	r.mu.Unlock()
	return context.WithValue(ctx, reservationContextKey{}, r)
}

func (r *slotReservation) Release() {
	r.mu.Lock()
	if r.released {
		r.mu.Unlock()
		return
	}
	r.released = true
	notify := r.bound || r.claimed
	r.mu.Unlock()
	r.factory.returnSlot(notify)
}

func (r *slotReservation) claim(factory *Factory) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.factory != factory || r.claimed || r.released {
		return false
	}
	r.claimed = true
	return true
}

// A reservation is acquired before a queued task becomes running. Binding it
// transfers the permit through the executor to this factory without exposing
// browser-specific admission details to the application layer.
func (f *Factory) TryReserveTransport(transport string) (port.TransportReservation, bool) {
	if transport != "browser" {
		return nil, true
	}
	f.slotMu.Lock()
	defer f.slotMu.Unlock()
	if f.lifetime.Err() != nil {
		return nil, false
	}
	select {
	case f.slots <- struct{}{}:
		return &slotReservation{factory: f}, true
	default:
		return nil, false
	}
}

func (f *Factory) reserveSessionSlot(ctx context.Context, interactive bool) (func(), error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := f.lifetime.Err(); err != nil {
		return nil, err
	}
	if reservation, ok := ctx.Value(reservationContextKey{}).(*slotReservation); ok && reservation.claim(f) {
		return reservation.Release, nil
	}
	if err := f.reserveSlot(ctx, interactive); err != nil {
		return nil, err
	}
	return f.releaseSlot, nil
}

func (f *Factory) reserveSlot(ctx context.Context, interactive bool) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := f.lifetime.Err(); err != nil {
			return err
		}
		f.slotMu.Lock()
		select {
		case f.slots <- struct{}{}:
			f.notifySlots()
			f.slotMu.Unlock()
			return nil
		default:
		}
		wake := f.slotWake
		f.slotMu.Unlock()
		if interactive {
			return port.ErrBrowserBusy
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-f.lifetime.Done():
			return f.lifetime.Err()
		case <-wake:
		}
	}
}

func (f *Factory) releaseSlot() {
	f.returnSlot(true)
}

func (f *Factory) returnSlot(notify bool) {
	f.slotMu.Lock()
	<-f.slots
	if notify {
		f.notifySlots()
	}
	f.slotMu.Unlock()
}

func (f *Factory) notifySlots() {
	close(f.slotWake)
	f.slotWake = make(chan struct{})
}
