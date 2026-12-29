package engine

import (
	"context"
	"log"
	"time"
)

// Power verifies a regional boot and controls the idle shutdown target.
type Power interface {
	CheckRunning(context.Context) error
	SetRunning(context.Context, bool) error
}

// Admission and departure change the player lists under the pool lock.
func (p *pool) occupied() bool {
	if p.recorder != nil && p.recorder.pending.Load() > 0 {
		return true
	}
	for _, r := range p.rooms {
		if len(r.players) > 0 {
			return true
		}
	}
	return false
}

// Engine owns the idle timer because Inspector may already have scaled to zero.
func (p *pool) manageIdle(ctx context.Context, group Power) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			if p.scaling != nil && p.scaling.refresh(ctx, p, now) {
				continue
			}
			p.checkIdle(ctx, group, now)
		}
	}
}

func (p *pool) checkIdle(ctx context.Context, group Power, now time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.lastActive.IsZero() || p.occupied() {
		p.lastActive = now
	}
	if p.draining || now.Sub(p.lastActive) < time.Minute {
		return
	}
	// Fence both allocation and late ticket redemption before requesting removal.
	p.draining = true
	p.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	err := group.SetRunning(ctx, false)
	p.mu.Lock()
	if err != nil {
		log.Printf("Engine idle shutdown: %v", err)
		p.draining = false
	}
}
