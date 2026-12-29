package engine

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"sync"
	"testing"
	"time"

	c "github.com/yohimik/millsmess/pkg/contracts"
	"github.com/yohimik/millsmess/pkg/session"
	"github.com/yohimik/millsmess/pkg/sessionengine"
)

const hash = "0123456789abcdef0123456789abcdef"

func testGame() sessionengine.Module {
	return Register(session.Profile{SimulationEncoding: "json", GameID: "counter", GameBuild: "test", SchemaHash: hash, TickRate: 30, MaxPlayers: 8}, func() session.Session { return &counter{} })
}

type counter struct {
	n     int
	ended bool
}

type record struct {
	session.Player
	X int
}

type snapshot struct {
	Node    string
	Players []record
}

func (*counter) Init() {}

func (*counter) OnJoin(session.Player) {}

func (*counter) OnLeave(int) {}

func (s *counter) OnInput(_ int, _, _ int64, b []byte) { s.n += int(b[0]) }

func (*counter) Tick(int64) {}

func (s *counter) Commit(v session.View) []byte {
	snap := snapshot{Node: v.Node}
	for _, p := range v.Players {
		snap.Players = append(snap.Players, record{p, s.n})
	}
	b, _ := json.Marshal(snap)
	return b
}

func (s *counter) End() { s.ended = true }

func TestSimulation(t *testing.T) {
	sim := &counter{}
	r := &room{game: sessionengine.New(sim)}
	w := &worker{pool: newPool(testGame(), nil)}
	r.node.Store(w)
	r.step(&worker{})
	if r.game.Tick() != 0 {
		t.Fatal("wrong owner")
	}
	r.step(w)
	p := &peer{room: r, updates: make(chan []byte, 1)}
	p.player = &participant{peer: p}
	r.players = []*participant{p.player}
	ctx := context.WithValue(t.Context(), peerKey{}, p)
	r.step(w)
	if len(p.updates) != 0 || w.InputFrame(ctx, &c.InputFrame{}) != invalid {
		t.Fatal("unattached")
	}
	p.attached = true
	r.game.Join(p.player.member())
	m := &c.InputFrame{Generation: "1", Sequence: "2", Data: c.InputFrameData{Entries: []c.InputEntry{{Payload: "!"}}}}
	if w.InputFrame(ctx, m) != invalid {
		t.Fatal("bad payload")
	}
	m.Data.Entries[0].Payload = "//8AAA=="
	check(t, w.InputFrame(ctx, m))
	m.Sequence = "1"
	m.Data.Entries[0].Payload = "AAAAAA=="
	check(t, w.InputFrame(ctx, m))
	if r.game.Sequence(p.player.Seat) != 2 || sim.n != 0 {
		t.Fatal("input applied outside tick or stale input accepted")
	}
	r.step(w)
	r.step(w)
	if len(p.updates) != 1 || sim.n != 255 {
		t.Fatal("latest input or bounded updates", sim.n)
	}
	<-p.updates
	check(t, w.InputFrame(ctx, &c.InputFrame{Generation: "1"}))
	r.step(w)
	if len(p.updates) != 0 {
		t.Fatal("unchanged JSON view")
	}
	check(t, w.InputFrame(ctx, &c.InputFrame{Generation: "1", Data: c.InputFrameData{Resync: true}}))
	r.step(w)
	if len(p.updates) != 1 {
		t.Fatal("missing requested resync")
	}
	m.Data.Resync = true
	check(t, w.InputFrame(ctx, m))
	r.step(w)
	<-p.updates
	r.step(w)
	if len(p.updates) != 1 {
		t.Fatal("dropped resync not retried")
	}
}

type slowGame struct {
	counter
	entered chan<- struct{}
	resume  <-chan struct{}
}

func (s *slowGame) Tick(n int64) {
	if n == 1 {
		s.entered <- struct{}{}
		<-s.resume
	}
}

func TestIndependentTicks(t *testing.T) {
	entered := make(chan struct{}, 2)
	resume := make(chan struct{})
	module := Register(testGame().Describe(), func() session.Session { return &slowGame{entered: entered, resume: resume} })
	worker := newPool(module, nil).newWorker("node", 2)
	check(t, worker.Allocate("left", "one", 1))
	check(t, worker.Allocate("right", "two", 1))
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { worker.Run(ctx); close(done) }()
	defer func() { cancel(); close(resume); <-done }()
	timeout := time.After(2 * time.Second)
	for range 2 {
		select {
		case <-entered:
		case <-timeout:
			t.Fatal("a blocked session stalled the other room")
		}
	}
}

func TestSessionSlots(t *testing.T) {
	pool := newPool(testGame(), nil)
	w := pool.newWorker("first", 1)
	other := pool.newWorker("other", 1)
	var group sync.WaitGroup
	for range 32 {
		group.Go(func() {
			err := w.Allocate(c.RoomID(rand.Text()), c.SessionID(rand.Text()), 2)
			if err != nil && err != ErrFull {
				t.Error(err)
			}
		})
	}
	group.Wait()
	if w.sessions != 1 || len(pool.rooms) != 1 {
		t.Fatal("parallel allocation oversubscribed worker")
	}
	var r *room
	for _, room := range pool.rooms {
		r = room
	}
	instance := r.game
	check(t, w.Allocate(r.code, r.session, 2))
	if w.Allocate(r.code, c.SessionID(rand.Text()), 2) != ErrRejected || r.game != instance {
		t.Fatal("retry replaced live game")
	}
	check(t, other.Allocate("occupied", "occupied", 1))
	m := &c.SyncRoomMember{OwnerEpoch: "2", Data: c.SyncRoomMemberData{RoomID: r.code, SessionID: r.session}}
	if other.Move(m) != ErrFull || r.node.Load() != w {
		t.Fatal("full destination")
	}
	other.CloseSession(m)
	other.CloseSession(&c.SyncRoomMember{OwnerEpoch: "1", Data: c.SyncRoomMemberData{RoomID: "occupied", SessionID: "occupied"}})
	check(t, other.Move(m))
	check(t, other.Move(m))
	if w.sessions != 0 || other.sessions != 1 || r.game != instance || r.epoch != 2 {
		t.Fatal("incorrect migration")
	}
	if w.Move(m) != ErrRejected {
		t.Fatal("stale epoch")
	}
	check(t, w.Allocate("new", "new", 1))
	w.expire(time.Now().Add(11 * time.Minute))
	if instance.Step(session.View{}) != nil || len(pool.rooms) != 0 || w.sessions != 0 || other.sessions != 0 {
		t.Fatal("leaked slots")
	}
	if other.Move(m) != ErrRejected {
		t.Fatal("expired room")
	}
}

func TestPoolIsolation(t *testing.T) {
	first := newPool(testGame(), nil).newWorker("node", 1)
	second := newPool(testGame(), nil).newWorker("node", 2)
	for _, w := range []*worker{first, second} {
		check(t, w.Allocate("same", "session", 1))
	}
	first.expire(time.Now().Add(time.Hour))
	if second.sessions != 1 || second.pool.rooms["same"].game.Step(session.View{}) == nil {
		t.Fatal("shared pool")
	}
	check(t, second.Allocate("second", "second", 1))
}

func TestInvalidAdmission(t *testing.T) {
	a := newPool(testGame(), nil)
	w := a.newWorker("node", 1)
	m := &c.SyncRoomMember{}
	ctx := t.Context()
	a.Serve(ctx, nil, nil, "", m)
	m.ExpiresAt = stamp(time.Now().Add(time.Minute))
	a.Serve(ctx, nil, nil, "ticket", m)
	check(t, w.Allocate("", "session", 1))
	a.Serve(ctx, nil, nil, "ticket", m)
	p := &peer{room: a.rooms[""], ticket: "wrong"}
	ctx = context.WithValue(ctx, peerKey{}, p)
	if a.dispatch(ctx, nil, p, header{}, 1, nil) != denied {
		t.Fatal("before attach")
	}
	p.attached = true
	if a.dispatch(ctx, nil, p, header{}, 1, nil) != invalid || w.MediaDescription(ctx, &c.MediaDescription{}) != denied {
		t.Fatal("invalid signal")
	}
	defer func() {
		if recover() == nil {
			t.Fatal("nonpositive session limit")
		}
	}()
	a.newWorker("zero", 0)
}
