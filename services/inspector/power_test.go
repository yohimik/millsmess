package inspector

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	c "github.com/yohimik/millsmess/pkg/contracts"
)

type fakePower struct{ calls []bool }

func (p *fakePower) SetRunning(_ context.Context, want bool) error {
	p.calls = append(p.calls, want)
	return nil
}
func TestConcurrentColdStart(t *testing.T) {
	var online atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if online.Load() {
			w.WriteHeader(204)
		} else {
			w.WriteHeader(503)
		}
	}))
	defer srv.Close()
	a := testRuntime(t)
	a.budget = 100
	p := &fakePower{}
	a.fleet = &fleet{power: p, endpoint: srv.URL}
	var wg sync.WaitGroup
	for range 64 {
		_, ctx := newParticipant(t, a)
		wg.Go(func() {
			err := a.CreateRoom(ctx, &c.CreateRoom{})
			if err == nil || err.Error() != "engine-starting" {
				t.Errorf("unexpected readiness: %v", err)
			}
		})
	}
	wg.Wait()
	if len(p.calls) != 1 || !p.calls[0] {
		t.Fatal(p.calls)
	}
	online.Store(true)
	if !a.fleet.ready(t.Context(), time.Now().Add(5*time.Second)) || len(p.calls) != 1 {
		t.Fatal("failed to observe running instance")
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
	a.fleet = &fleet{next: time.Now().Add(time.Minute)}
	if a.CreateRoom(h, req) == nil || a.JoinRoom(h, join) == nil {
		t.Fatal("warming")
	}
	a.fleet = nil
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
