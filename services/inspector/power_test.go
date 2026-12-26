package inspector

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	c "github.com/yohimik/millsmess/pkg/contracts"
)

type fakePower struct{ calls []bool }

func (p *fakePower) SetRunning(_ context.Context, want bool) error {
	p.calls = append(p.calls, want)
	return nil
}
func TestPower(t *testing.T) {
	a := testRuntime(t)
	p := &fakePower{}
	f := &fleet{power: p, endpoint: ":"}
	now := time.Now()
	if _, err := f.reconcile(t.Context(), now, true); err == nil {
		t.Fatal("invalid address")
	}
	for _, test := range []struct {
		status        int
		active, ready bool
		after         int
		calls         int
	}{
		{503, true, false, 0, 1}, {204, true, true, 1, 1}, {204, false, false, 20, 1}, {200, false, false, 62, 1}, {204, false, false, 63, 2}, {204, false, false, 64, 2},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(test.status) }))
		f.endpoint = srv.URL
		got, err := f.reconcile(t.Context(), now.Add(time.Duration(test.after)*time.Second), test.active)
		srv.Close()
		if err != nil || got != test.ready || len(p.calls) != test.calls {
			t.Fatal(test, p.calls, err)
		}
	}
	if !p.calls[0] || p.calls[1] {
		t.Fatal(p.calls)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2300*time.Millisecond)
	defer cancel()
	newParticipant(t, a)
	a.manage(ctx, f)
	if !a.warming || len(p.calls) != 3 {
		t.Fatal("should wake closed engine")
	}
}
func TestPublicPairs(t *testing.T) {
	a := testRuntime(t)
	a.profile.MatchPairs = true
	host, h := newParticipant(t, a)
	other, o := newParticipant(t, a)
	third, x := newParticipant(t, a)
	req := &c.CreateRoom{Data: c.CreateRoomData{GameID: "counter", RegionID: "local", Settings: c.RoomSettings{Visibility: "public", MaxPlayers: 2}}}
	join := &c.JoinRoom{Data: c.JoinRoomData{Role: "player", SimulationEncodings: &[]c.SimulationEncoding{"json"}}}
	a.warming = true
	if a.CreateRoom(h, req) == nil || a.JoinRoom(h, join) == nil {
		t.Fatal("warming")
	}
	a.warming = false
	check(t, a.CreateRoom(h, req))
	check(t, a.CreateRoom(o, req))
	if host.room != other.room || host.room.node == nil {
		t.Fatal("not paired")
	}
	join.Data.RoomID = c.ID(host.room.code)
	if a.JoinRoom(x, join) == nil {
		t.Fatal("stole reserved seat")
	}
	check(t, a.JoinRoom(o, join))
	check(t, a.JoinRoom(h, join))
	check(t, a.presence(o, "closed"))
	if a.JoinRoom(x, join) == nil {
		t.Fatal("rejoined completed pair")
	}
	check(t, a.CreateRoom(x, req))
	if third.room == host.room {
		t.Fatal("refilled round")
	}
	fourth, y := newParticipant(t, a)
	check(t, a.CreateRoom(y, req))
	if fourth.room != third.room {
		t.Fatal("second pair")
	}
	_, z := newParticipant(t, a)
	if a.CreateRoom(z, req) != capacity {
		t.Fatal("unexpected session")
	}
}
