package inspector

import (
	"context"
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
	for _, id := range []string{"a", "b"} {
		workers = append(workers, Target{ID: id, Commands: fakeCommands{}, Limit: func(context.Context) (int, error) { return 1, nil }})
	}
	b, _, stop, err := NewLobby(t.Context(), NewGuests([32]byte{}), session.Profile{SimulationEncoding: "json", GameID: "counter", MaxPlayers: 6}, "local", false, budget, workers, options...)
	check(t, err)
	t.Cleanup(stop)
	return b.(*placement).runtime
}

func TestGlobalConnectionLimits(t *testing.T) {
	const key = "MILLSMESS_INSPECTOR_CONNECTIONS_PER_PRINCIPAL"
	for _, raw := range []string{"", "1.5", "-1", "0", "17"} {
		t.Setenv(key, raw)
		if _, _, _, err := NewLobby(t.Context(), nil, session.Profile{}, "us", false, budget, nil); err == nil {
			t.Fatalf("accepted %q", raw)
		}
	}
	t.Setenv(key, "1")
	one := testRuntime(t)
	many := testRuntime(t, WithConnectionsPerPrincipal(16))
	player := Principal{Player: id(), Expiry: time.Now().Add(time.Hour)}
	for lobby, limit := range map[*runtime]int{one: 1, many: 16} {
		var active []<-chan []byte
		for i := 0; i <= limit; i++ {
			m := &c.AdmitConnection{Data: c.AdmitConnectionData{ConnectionID: id(), Generation: count(int64(i + 1))}}
			done, err := lobby.connections.admit(t.Context(), m, player)
			check(t, err)
			if _, err := lobby.connections.admit(t.Context(), m, player); err != denied {
				t.Fatal("duplicate", err)
			}
			active = append(active, done)
		}
		for i, done := range active {
			select {
			case raw := <-done:
				var event c.ConnectionSuperseded
				if i != 0 || json.Unmarshal(raw, &event) != nil || event.Data.Generation != "1" {
					t.Fatal("wrong connection evicted", i)
				}
			default:
				if i == 0 {
					t.Fatal("oldest still active", limit)
				}
			}
		}
	}
}

func newParticipant(t *testing.T, a *runtime) (*peer, context.Context) {
	t.Helper()
	p := &peer{Principal: Principal{Player: id()}, connection: id()}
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
	code := c.ID(host.room.code)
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
	check(t, a.StartSession(ctx, &c.StartSession{Data: c.StartSessionData{RoomID: c.ID(first.code)}}))
	second, next := create()
	start := &c.StartSession{Data: c.StartSessionData{RoomID: c.ID(second.code)}}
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
	grant, err := a.ins.IssueGuestToken.Call(ctx, &c.IssueGuestToken{})
	check(t, err)
	call := func(m any) ports.PlacementResponse {
		body, _ := json.Marshal(m)
		return b.place(ctx, "connection", body)
	}
	verify := &c.VerifyToken{Type: c.MessageTypeVerifyToken, Data: c.VerifyTokenData{Token: grant.Token}}
	reply := call(verify)
	if reply.Error != "" || call(verify).Error == "" {
		t.Fatal("duplicate verification", reply)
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
	second := &peer{Principal: host.Principal, connection: id()}
	n := context.WithValue(t.Context(), peerKey{}, second)
	check(t, a.presence(n, "connected"))
	third := context.WithValue(t.Context(), peerKey{}, &peer{Principal: host.Principal, connection: id()})
	create := &c.CreateRoom{Data: c.CreateRoomData{GameID: "counter", RegionID: "local", Settings: c.RoomSettings{Visibility: "public", MaxPlayers: 2}}}
	check(t, a.CreateRoom(n, create))
	r := second.room
	join := &c.JoinRoom{Data: c.JoinRoomData{RoomID: c.ID(r.code), Role: "player", SimulationEncodings: &[]c.SimulationEncoding{"json"}}}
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
