package engine

import (
	"context"
	"errors"
	"testing"
	"time"

	c "github.com/yohimik/millsmess/pkg/contracts"
)

type testPower struct {
	calls int
	fail  bool
}

func TestIdleCutoffPerSeat(t *testing.T) {
	w := newPool(testGame(), nil).newWorker("eu-1", 1)
	check(t, w.Allocate("room", "session", 2))
	r := w.pool.rooms["room"]
	deadline := time.Now()
	start := deadline.Add(-2 * time.Minute)
	add := func(id c.PlayerID) (*peer, context.Context) {
		ctx, cancel := context.WithCancel(t.Context())
		p := &peer{Player: id, room: r, attached: true, updates: make(chan []byte, 1),
			lastInput: start, disconnect: cancel}
		reserveSeat(r, p)
		r.game.Join(p.player.member())
		return p, context.WithValue(ctx, peerKey{}, p)
	}
	still, a := add("still")
	steering, b := add("steering")
	// The default policy must allow a motionless player in games like Staring Contest.
	r.step(w)
	if a.Err() != nil || b.Err() != nil {
		t.Fatal("idle cutoff enabled without a game policy")
	}
	still.path.mode, still.path.compact = "udp", true
	w.paths.bind(a, still, &c.AttachAckData{})
	send := func([]byte) bool { return true }
	still.receiveGame(a, "udp", []byte{4, 2, 1}, send)
	if !still.lastInput.After(start) {
		t.Fatal("new UDP input did not renew the seat")
	}
	still.lastInput = start
	for _, packet := range [][]byte{{4, 2, 1}, {4, 1, 2}, {255}, {0, 0, 0, 0, 1}} {
		still.receiveGame(a, "udp", packet, send)
	}
	check(t, w.PingSession(a, &c.PingSession{}))
	check(t, w.InputFrame(b, &c.InputFrame{Generation: "1", Sequence: "1", Data: c.InputFrameData{
		Entries: []c.InputEntry{{Payload: "AQ=="}}}}))
	r.expireInputs(deadline.Add(-time.Nanosecond), 2*time.Minute)
	if a.Err() != nil || b.Err() != nil || still.lastInput != start {
		t.Fatal("early expiry or non-game activity renewed the seat")
	}
	w.profile.InputIdleSeconds = 120
	r.step(w)
	if a.Err() == nil || b.Err() != nil {
		t.Fatal("must disconnect only the inactive player")
	}
	w.release(still)
	g := &testPower{}
	w.checkIdle(t.Context(), g, deadline.Add(time.Minute))
	if g.calls != 0 {
		t.Fatal("active seat lost its VM")
	}
	w.release(steering)
	w.checkIdle(t.Context(), g, deadline.Add(2*time.Minute))
	if g.calls != 1 {
		t.Fatal("empty VM did not shut down")
	}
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
