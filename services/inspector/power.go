package inspector

import (
	"context"
	"log"
	"net/http"
	"time"
)

type power interface {
	SetRunning(context.Context, bool) error
}

type fleet struct {
	power    power
	endpoint string
	next     time.Time
}

// Called under the regional lobby lock. All players share one readiness
// probe and wake request per retry interval until Engine is reachable.
func (f *fleet) ready(ctx context.Context, now time.Time) bool {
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
		if res.StatusCode == 200 || res.StatusCode == 204 {
			return true
		}
	}
	wake, stop := context.WithTimeout(ctx, 4*time.Second)
	defer stop()
	if err := f.power.SetRunning(wake, true); err != nil {
		log.Printf("Engine wake: %v", err)
	}
	f.next = time.Now().Add(3 * time.Second)
	return false
}
