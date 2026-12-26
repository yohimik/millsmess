package host

import (
	"context"
	"testing"
	"time"

	c "github.com/staringfun/millsmess/pkg/contracts"
	"github.com/staringfun/millsmess/services/inspector"
)

func newParticipant(t *testing.T, a *runtime) (*peer, context.Context) {
	t.Helper()
	p := &peer{Principal: inspector.Principal{Player: id()}, connection: id(), updates: make(chan []byte, 1)}
	ctx := context.WithValue(t.Context(), peerKey{}, p)
	check(t, (&gateway{runtime: a}).presence(ctx, "connected"))
	return p, ctx
}

func TestAdmissionAndMigration(t *testing.T) {
	a := testRuntime(t)
	g := gateway{runtime: a}
	host, h := newParticipant(t, a)
	next, n := newParticipant(t, a)
	third, extra := newParticipant(t, a)
	if g.presence(h, "connected") != capacity || g.Connect(h, &c.Connect{}) != denied {
		t.Fatal("duplicate connection")
	}
	check(t, a.ReportPresence(h, &c.ReportPresence{Data: c.ReportPresenceData{State: "closed", Generation: &next.generation}}))
	if a.online[string(host.Player)] != host {
		t.Fatal("stale close removed host")
	}
	if a.StartSession(n, &c.StartSession{}) != denied || a.JoinRoom(n, &c.JoinRoom{}) == nil {
		t.Fatal("no room")
	}
	create := &c.CreateRoom{Data: c.CreateRoomData{GameID: "counter", RegionID: "local", Settings: c.RoomSettings{MaxPlayers: 2}}}
	check(t, a.CreateRoom(h, create))
	if a.CreateRoom(h, create) != invalid {
		t.Fatal("created twice")
	}
	r := host.room
	start := &c.StartSession{Data: c.StartSessionData{RoomID: c.ID(r.code)}}
	for _, w := range a.workers {
		w.load = budget
	}
	if a.StartSession(h, start) != capacity {
		t.Fatal("overloaded")
	}
	for _, w := range a.workers {
		w.load = 0
	}
	check(t, a.StartSession(h, start))
	join := &c.JoinRoom{Data: c.JoinRoomData{RoomID: c.ID(r.code), Role: "player"}}
	if a.JoinRoom(h, join) != denied {
		t.Fatal("missing encoding")
	}
	join.Data.SimulationEncodings = &[]c.SimulationEncoding{"json"}
	check(t, a.JoinRoom(h, join))
	old := r.node.Load()
	if old.SyncRoomMember(h, &c.SyncRoomMember{}) != denied {
		t.Fatal("stale epoch")
	}
	if a.dispatch(h, host, header{}, 1, nil) != denied {
		t.Fatal("input before attach")
	}
	host.deadline = time.Now().Add(-time.Second)
	attach := &c.Attach{Data: c.AttachData{Protocol: 1, Supported: []int64{1}, Ticket: &host.ticket, SimulationEncodings: []c.SimulationEncoding{"json"}, SchemaHash: hash}}
	if old.Attach(h, attach) != denied {
		t.Fatal("expired ticket")
	}
	host.deadline = time.Now().Add(time.Minute)
	check(t, old.Attach(h, attach))
	if a.dispatch(h, host, header{}, 1, nil) != invalid {
		t.Fatal("bad stream")
	}
	original := r.session
	instance := r.game
	old.load = budget
	dest := a.workers[1]
	dest.load = budget
	if a.JoinRoom(n, join) != capacity || r.node.Load() != old {
		t.Fatal("move without capacity")
	}
	dest.load = 0
	check(t, a.JoinRoom(n, join))
	if r.node.Load() != dest || r.epoch != 2 || r.session != original || r.game != instance || dest.load != 3 || old.load != budget-2 || !host.attached {
		t.Fatal("incorrect migration")
	}
	if err := a.JoinRoom(extra, join); err == nil || err.Error() != "room-full" {
		t.Fatal("over capacity", err)
	}
	check(t, g.presence(h, "closed"))
	if r.owner != next.Player {
		t.Fatal("no host transfer")
	}
	check(t, g.presence(n, "closed"))
	if !instance.(*counter).ended {
		t.Fatal("missing End")
	}
	if dest.load != 0 || len(a.rooms) != 0 {
		t.Fatal("room leaked")
	}
	check(t, g.presence(extra, "closed"))
	if a.online[string(third.Player)] != nil {
		t.Fatal("stale presence")
	}
}

func TestSimulation(t *testing.T) {
	sim := &counter{}
	r := &room{game: sim}
	w := &worker{}
	r.node.Store(w)
	r.step(&worker{})
	if r.tick != 0 {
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
	m := &c.InputFrame{Generation: "1", Sequence: "2", Data: c.InputFrameData{Entries: []c.InputEntry{{Payload: "!"}}}}
	if w.InputFrame(ctx, m) != invalid {
		t.Fatal("bad payload")
	}
	m.Data.Entries[0].Payload = "//8AAA=="
	check(t, w.InputFrame(ctx, m))
	m.Sequence = "1"
	m.Data.Entries[0].Payload = "AAAAAA=="
	check(t, w.InputFrame(ctx, m))
	if p.player.input != 2 || sim.n != 0 {
		t.Fatal("input applied outside tick or stale input accepted")
	}
	r.step(w)
	r.step(w)
	if len(p.updates) != 1 || sim.n != 255 {
		t.Fatal("latest input or bounded updates", sim.n)
	}
}

func TestStartAndStop(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	if testRun(ctx, []string{"-engines", "0"}) == nil || testRun(ctx, []string{"-engines", "invalid"}) == nil || testRun(ctx, []string{"-listen", "invalid"}) == nil {
		t.Fatal("invalid options accepted")
	}
	cancel()
	if _, err := testLocal(ctx, 1, false); err != context.Canceled {
		t.Fatal(err)
	}
	live, stop := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer stop()
	check(t, testRun(live, []string{"-listen", "127.0.0.1:0", "-video"}))
}

func TestVisitorLeavesBeforeHostJoins(t *testing.T) {
	a := testRuntime(t)
	g := gateway{runtime: a}
	host, h := newParticipant(t, a)
	visitor, n := newParticipant(t, a)
	check(t, a.CreateRoom(h, &c.CreateRoom{Data: c.CreateRoomData{GameID: "counter", RegionID: "local", Settings: c.RoomSettings{MaxPlayers: 2}}}))
	code := c.ID(host.room.code)
	check(t, a.StartSession(h, &c.StartSession{Data: c.StartSessionData{RoomID: code}}))
	join := &c.JoinRoom{Data: c.JoinRoomData{RoomID: code, Role: "player", SimulationEncodings: &[]c.SimulationEncoding{"json"}}}
	aborted, cancel := context.WithCancel(n)
	cancel()
	if err := a.JoinRoom(aborted, join); err != context.Canceled || visitor.room != nil || visitor.player != nil {
		t.Fatal("cancelled join leaked a reservation", err)
	}
	check(t, a.JoinRoom(n, join))
	check(t, g.presence(n, "closed"))
	check(t, a.JoinRoom(h, join))
	check(t, g.presence(h, "closed"))
	if len(a.rooms) != 0 || a.workers[0].load != 0 {
		t.Fatal("leaked room")
	}
}
