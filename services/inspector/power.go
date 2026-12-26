package inspector

import (
	"context"
	"log"
	"net/http"
	"time"
)

// Only authenticated regional connections can wake an Engine. Inspector
// reconciles periodically, including after a restart during an idle period.
type power interface {
	SetRunning(context.Context, bool) error
}
type fleet struct {
	power            power
	endpoint         string
	lastActive, next time.Time
}

func (f *fleet) reconcile(ctx context.Context, now time.Time, active bool) (bool, error) {
	if active {
		f.lastActive = now
	} else if now.Sub(f.lastActive) < time.Minute {
		return false, nil
	}
	if now.Before(f.next) {
		return false, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	probe, stop := context.WithTimeout(ctx, time.Second)
	defer stop()
	req, err := http.NewRequestWithContext(probe, "GET", f.endpoint+"/occupancy", nil)
	if err != nil {
		return false, err
	}
	res, err := http.DefaultClient.Do(req)
	if err == nil {
		res.Body.Close()
		if res.StatusCode == http.StatusOK || res.StatusCode == http.StatusNoContent {
			if active {
				return true, nil
			}
			// Protect live sessions if Inspector was restarted.
			if res.StatusCode == http.StatusOK {
				return false, nil
			}
		}
	}
	if !active {
		f.next = now.Add(time.Minute)
	}
	return false, f.power.SetRunning(ctx, active)
}

func (a *runtime) manage(ctx context.Context, f *fleet) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	f.lastActive = time.Now()
	wasActive := false
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			a.mu.Lock()
			active := len(a.online) > 0
			a.mu.Unlock()
			if active != wasActive {
				f.next = time.Time{}
				wasActive = active
			}
			ready, err := f.reconcile(ctx, now, active)
			if err != nil {
				log.Printf("Engine power %s: %v", a.region, err)
			}
			a.mu.Lock()
			a.warming = !ready
			a.mu.Unlock()
		}
	}
}
