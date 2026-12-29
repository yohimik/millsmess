package inspector

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"testing"
	"time"

	c "github.com/yohimik/millsmess/pkg/contracts"
	"github.com/yohimik/millsmess/pkg/ports"
	"github.com/yohimik/millsmess/pkg/session"
)

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

const budget = 12

type fakeCommands struct{}

func (fakeCommands) PlaceSession(ctx context.Context, _ *c.PlaceSession) error { return ctx.Err() }

func (fakeCommands) SyncRoomMember(ctx context.Context, _ *c.SyncRoomMember) error { return ctx.Err() }

func testRuntime(t *testing.T, options ...Option) *runtime {
	var workers []Target
	for _, id := range []c.EngineID{"a", "b"} {
		workers = append(workers, Target{ID: id, Commands: fakeCommands{}, Limit: func(context.Context) (int, error) { return 1, nil }})
	}
	b, err := NewLobby(t.Context(), session.Profile{SimulationEncoding: "json", GameID: "counter", MaxPlayers: 6}, "local", false, budget, workers, options...)
	check(t, err)
	t.Cleanup(func() { b.Service().HardStop() })
	return b.(*placement).runtime
}

func newParticipant(t *testing.T, a *runtime) (*peer, context.Context) {
	t.Helper()
	p := &peer{Principal: Principal{Player: c.PlayerID(rand.Text())}, connection: c.ConnectionID(rand.Text())}
	ctx := context.WithValue(t.Context(), peerKey{}, p)
	check(t, a.presence(ctx, "connected"))
	return p, ctx
}

func TestAdmissionAndMigration(t *testing.T) {
	a := testRuntime(t)
	g := a
	host, h := newParticipant(t, a)
	next, n := newParticipant(t, a)
	third, extra := newParticipant(t, a)
	if g.presence(h, "connected") != capacity {
		t.Fatal("duplicate connection")
	}
	check(t, a.ReportPresence(h, &c.ReportPresence{Data: c.ReportPresenceData{State: "closed", Generation: &next.generation}}))
	if a.online[host.connection] != host {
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
	start := &c.StartSession{Data: c.StartSessionData{RoomID: r.code}}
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
	join := &c.JoinRoom{Data: c.JoinRoomData{RoomID: r.code, Role: "player"}}
	if a.JoinRoom(h, join) != denied {
		t.Fatal("missing encoding")
	}
	join.Data.SimulationEncodings = &[]c.SimulationEncoding{"json"}
	check(t, a.JoinRoom(h, join))
	old := r.node
	original := r.session

	old.load = budget
	dest := a.workers[1]
	dest.load = budget
	if a.JoinRoom(n, join) != capacity || r.node != old {
		t.Fatal("move without capacity")
	}
	dest.load = 0
	check(t, a.JoinRoom(n, join))
	if r.node != dest || r.epoch != 2 || r.session != original || dest.sessions != 1 || old.sessions != 0 || dest.load != 3 || old.load != budget-2 || !host.joined {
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

	if dest.load != 0 || len(a.rooms) != 0 {
		t.Fatal("room leaked")
	}
	check(t, g.presence(extra, "closed"))
	if a.online[third.connection] != nil {
		t.Fatal("stale presence")
	}
}

func TestVisitorLeavesBeforeHostJoins(t *testing.T) {
	a := testRuntime(t)
	g := a
	host, h := newParticipant(t, a)
	visitor, n := newParticipant(t, a)
	check(t, a.CreateRoom(h, &c.CreateRoom{Data: c.CreateRoomData{GameID: "counter", RegionID: "local", Settings: c.RoomSettings{MaxPlayers: 2}}}))
	code := host.room.code
	check(t, a.StartSession(h, &c.StartSession{Data: c.StartSessionData{RoomID: code}}))
	join := &c.JoinRoom{Data: c.JoinRoomData{RoomID: code, Role: "player", SimulationEncodings: &[]c.SimulationEncoding{"json"}}}
	aborted, cancel := context.WithCancel(n)
	cancel()
	if err := a.JoinRoom(aborted, join); err != capacity || visitor.room != nil || visitor.joined {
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

func TestExpiredReservations(t *testing.T) {
	a := testRuntime(t)
	a.workers = a.workers[:1]
	create := func() (*room, context.Context) {
		p, ctx := newParticipant(t, a)
		check(t, a.CreateRoom(ctx, &c.CreateRoom{Data: c.CreateRoomData{GameID: "counter", RegionID: "local", Settings: c.RoomSettings{MaxPlayers: 2}}}))
		return p.room, ctx
	}
	first, ctx := create()
	check(t, a.StartSession(ctx, &c.StartSession{Data: c.StartSessionData{RoomID: first.code}}))
	second, next := create()
	start := &c.StartSession{Data: c.StartSessionData{RoomID: second.code}}
	if a.StartSession(next, start) != capacity {
		t.Fatal("unexpired reservation reused")
	}
	first.pendingUntil = time.Now().Add(-time.Second)
	check(t, a.StartSession(next, start))
	if first.session != "" || a.workers[0].sessions != 1 {
		t.Fatal("reservation leak")
	}
}

func TestPrivatePlacementBoundary(t *testing.T) {
	a := testRuntime(t)
	b := &placement{runtime: a}
	ctx := t.Context()

	call := func(m any) ports.PlacementResponse {
		body, _ := json.Marshal(m)
		return b.place(ctx, "connection", body)
	}
	player := c.PlayerID(rand.Text())
	expires := stamp(time.Now().Add(time.Hour))
	presence := &c.ReportPresence{Type: c.MessageTypeReportPresence, Data: c.ReportPresenceData{State: "connected", ConnectionID: "connection", PlayerID: &player, ExpiresAt: &expires}}
	if call(&c.VerifyToken{Type: c.MessageTypeVerifyToken}).Error == "" {
		t.Fatal("Inspector accepted a token")
	}
	reply := call(presence)
	if reply.Error != "" || reply.Generation == "" || call(presence).Error == "" {
		t.Fatal("binding", reply)
	}
	for _, msg := range []any{&c.ReportPresence{Type: c.MessageTypeReportPresence}, &c.Connect{Type: c.MessageTypeConnect}} {
		if call(msg).Error == "" {
			t.Fatal("malformed call")
		}
	}
	existing := b.online["connection"]
	existing.Expiry = time.Now().Add(-time.Second)
	if call(&c.JoinRoom{Type: c.MessageTypeJoinRoom}).Error == "" {
		t.Fatal("expired principal")
	}
}

func TestOneSeatPerPlayerAcrossConnections(t *testing.T) {
	a := testRuntime(t)
	a.profile.MatchPairs = true
	host, h := newParticipant(t, a)
	second := &peer{Principal: host.Principal, connection: c.ConnectionID(rand.Text())}
	n := context.WithValue(t.Context(), peerKey{}, second)
	check(t, a.presence(n, "connected"))
	third := context.WithValue(t.Context(), peerKey{}, &peer{Principal: host.Principal, connection: c.ConnectionID(rand.Text())})
	create := &c.CreateRoom{Data: c.CreateRoomData{GameID: "counter", RegionID: "local", Settings: c.RoomSettings{Visibility: "public", MaxPlayers: 2}}}
	check(t, a.CreateRoom(n, create))
	r := second.room
	join := &c.JoinRoom{Data: c.JoinRoomData{RoomID: r.code, Role: "player", SimulationEncodings: &[]c.SimulationEncoding{"json"}}}
	if a.JoinRoom(h, join) != denied {
		t.Fatal("same player claimed a second seat")
	}
	check(t, a.CreateRoom(h, create))
	if host.room == r {
		t.Fatal("paired player with itself")
	}
	check(t, a.presence(h, "closed"))
	check(t, a.presence(third, "connected"))
	check(t, a.presence(h, "closed"))
	if a.binding(host.Player, r) != second || len(a.byPlayer[host.Player]) != 2 {
		t.Fatal("stale close removed another connection")
	}
	check(t, a.JoinRoom(n, join))
	check(t, a.presence(n, "closed"))
	check(t, a.presence(third, "closed"))
	if len(a.byPlayer)+len(a.online)+len(a.rooms) != 0 {
		t.Fatal("presence or seat leaked")
	}
}

func TestReserveGrowingRoomAndSpillNewRooms(t *testing.T) {
	a := testRuntime(t)
	a.reserve = true
	pressure := 0
	a.workers[0].Capacity = func(context.Context) (int, int, error) { return 8, pressure, nil }
	a.workers[1].Capacity = func(context.Context) (int, int, error) { return 8, 10, nil }
	create := func() (context.Context, *room) {
		p, ctx := newParticipant(t, a)
		check(t, a.CreateRoom(ctx, coldRequest()))
		check(t, a.StartSession(ctx, &c.StartSession{Data: c.StartSessionData{RoomID: p.room.code}}))
		return ctx, p.room
	}
	host, first := create()
	_, second := create()
	if first.node != second.node || first.node.load != 6 {
		t.Fatal("rooms failed to share VM")
	}
	pressure = 70
	_, third := create()
	if third.node == first.node {
		t.Fatal("new room ignored worker")
	}
	join := &c.JoinRoom{Data: c.JoinRoomData{RoomID: first.code, Role: "player", SimulationEncodings: &[]c.SimulationEncoding{"json"}}}
	check(t, a.JoinRoom(host, join))
	visitor, v := newParticipant(t, a)
	pressure = 100
	check(t, a.JoinRoom(v, join))
	if visitor.output["engineNode"] != "a" || first.node.load != 6 || first.epoch != 1 {
		t.Fatal("lost reservation", visitor.output)
	}
	check(t, a.presence(host, "closed"))
	check(t, a.presence(v, "closed"))
	if first.node != nil || second.node.load != 3 {
		t.Fatal("reservation leak")
	}
}

func TestOpenClassroomReservesActualSeats(t *testing.T) {
	for _, reserve := range []bool{false, true} {
		a := testRuntime(t)
		a.reserve = reserve
		host, ctx := newParticipant(t, a)
		create := &c.CreateRoom{Data: c.CreateRoomData{GameID: "counter", RegionID: "local", Settings: c.RoomSettings{MaxPlayers: 0}}}
		if a.CreateRoom(ctx, create) != invalid {
			t.Fatal("finite profile allowed an open room")
		}
		a.profile.MaxPlayers = 0
		check(t, a.CreateRoom(ctx, create))
		r := host.room
		check(t, a.StartSession(ctx, &c.StartSession{Data: c.StartSessionData{RoomID: r.code}}))
		join := &c.JoinRoom{Data: c.JoinRoomData{RoomID: r.code, Role: "player", SimulationEncodings: &[]c.SimulationEncoding{"json"}}}
		check(t, a.JoinRoom(ctx, join))
		for range 300 {
			_, student := newParticipant(t, a)
			check(t, a.JoinRoom(student, join))
		}
		if r.limit != 0 || len(r.players) != 301 || r.node.load != 302 {
			t.Fatal("open admission", len(r.players), r.node.load)
		}
		node := r.node
		for len(r.players) > 0 {
			p := r.players[len(r.players)-1]
			check(t, a.presence(context.WithValue(t.Context(), peerKey{}, p), "closed"))
		}
		if len(a.rooms) != 0 || node.load != 0 || node.sessions != 0 {
			t.Fatal("open session leaked")
		}
	}
}
