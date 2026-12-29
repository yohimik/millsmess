package inspector

import (
	"context"
	"log"
	"net/http"
	"time"
)

type power interface {
	CheckRunning(context.Context) error
	StartIfStopped(context.Context) (bool, error)
	CancelStart(context.Context) error
}

type fleet struct {
	power    power
	endpoint string
	next     time.Time
	waiting  map[*peer]struct{}
	starting bool
}

// Called under the regional lobby lock. All players share one readiness
// probe and wake request per retry interval until Engine is reachable.
func (f *fleet) ready(ctx context.Context, p *peer, now time.Time) bool {
	if f.waiting == nil {
		f.waiting = make(map[*peer]struct{})
	}
	f.waiting[p] = struct{}{}
	if now.Before(f.next) {
		return false
	}
	probe, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(probe, http.MethodGet, f.endpoint+"/occupancy", nil)
	if err != nil {
		return false
	}
	res, err := http.DefaultClient.Do(req)
	if err == nil {
		res.Body.Close()
		// During asynchronous deletion the old private endpoint may still
		// answer. Validate an idle Engine before giving it the first seat.
		if res.StatusCode == http.StatusNoContent && !f.starting {
			check, stop := context.WithTimeout(ctx, 4*time.Second)
			defer stop()
			if f.power.CheckRunning(check) != nil {
				f.next = time.Now().Add(3 * time.Second)
				return false
			}
		}
		if res.StatusCode == http.StatusOK || res.StatusCode == http.StatusNoContent {
			f.waiting, f.starting = nil, false
			return true
		}
	}
	if !f.starting {
		wake, stop := context.WithTimeout(ctx, 4*time.Second)
		defer stop()
		f.starting, err = f.power.StartIfStopped(wake)
		if err != nil {
			log.Printf("Engine wake: %v", err)
		}
	}
	f.next = time.Now().Add(3 * time.Second)
	return false
}

// Serialize the final resize with placements under the same lobby lock. A
// delayed cancellation must never race a new player's wake in this region.
func (f *fleet) leave(ctx context.Context, p *peer) {
	if _, ok := f.waiting[p]; !ok {
		return
	}
	delete(f.waiting, p)
	if len(f.waiting) != 0 {
		return
	}
	f.next = time.Time{}
	if !f.starting {
		return
	}
	f.starting = false
	stop, cancel := context.WithTimeout(context.WithoutCancel(ctx), 4*time.Second)
	defer cancel()
	// Compute may briefly reject a resize while accepting the previous one.
	for attempt := 0; ; attempt++ {
		err := f.power.CancelStart(stop)
		if err == nil {
			return
		}
		if attempt == 3 || stop.Err() != nil {
			log.Printf("Engine startup cancellation: %v", err)
			return
		}
		time.Sleep(200 * time.Millisecond << attempt)
	}
}
