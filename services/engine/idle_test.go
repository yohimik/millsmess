package engine

import (
	"context"
	"errors"
	"testing"
	"time"
)

type testPower struct {
	calls int
	fail  bool
}

func (g *testPower) CheckRunning(ctx context.Context) error {
	if g.fail {
		return context.Canceled
	}
	return nil
}

func TestCanceledBootRejectsBeforeOpeningBackends(t *testing.T) {
	cfg := Config{Region: "us", Power: &testPower{fail: true}}
	if _, err := NewServer(t.Context(), testGame(), cfg); !errors.Is(err, context.Canceled) {
		t.Fatal("canceled boot reached backend setup", err)
	}
}

func (g *testPower) SetRunning(_ context.Context, want bool) error {
	if want {
		panic("unexpected wake")
	}
	g.calls++
	if g.fail {
		return errors.New("unavailable")
	}
	return nil
}
func TestIdleShutdown(t *testing.T) {
	p := newPool(testGame(), nil)
	w := p.newWorker("us-1", 1)
	g := &testPower{fail: true}
	now := time.Now()
	p.checkIdle(t.Context(), g, now)
	p.rooms["a"] = &room{players: []*participant{{}}}
	p.checkIdle(t.Context(), g, now.Add(time.Hour))
	delete(p.rooms, "a")
	p.checkIdle(t.Context(), g, now.Add(time.Hour+59*time.Second))
	if g.calls != 0 {
		t.Fatal("premature shutdown")
	}
	p.checkIdle(t.Context(), g, now.Add(time.Hour+time.Minute))
	if p.draining || g.calls != 1 {
		t.Fatal("failed shutdown blocked admissions")
	}
	g.fail = false
	p.checkIdle(t.Context(), g, now.Add(2*time.Hour))
	p.checkIdle(t.Context(), g, now.Add(3*time.Hour))
	if !p.draining || g.calls != 2 || w.Allocate("b", "s", 1) != ErrFull {
		t.Fatal("drain fence")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	p.manageIdle(ctx, g)
}
