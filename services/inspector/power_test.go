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

type fakePower struct {
	wakes, cancels, busy int
	running              bool
}

func (p *fakePower) CheckRunning(context.Context) error {
	if p.running {
		return nil
	}
	return context.Canceled
}

func (p *fakePower) StartIfStopped(context.Context) (bool, error) {
	p.wakes++
	return !p.running, nil
}

func (p *fakePower) CancelStart(ctx context.Context) error {
	p.cancels++
	if p.cancels <= p.busy {
		return context.DeadlineExceeded
	}
	return ctx.Err()
}

func coldLobby(t *testing.T) (*runtime, *fakePower, *atomic.Bool) {
	t.Helper()
	var online atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if online.Load() {
			w.WriteHeader(204)
		} else {
			w.WriteHeader(503)
		}
	}))
	t.Cleanup(srv.Close)
	a := testRuntime(t)
	p := &fakePower{}
	a.fleet = &fleet{power: p, endpoint: srv.URL}
	return a, p, &online
}

func coldRequest() *c.CreateRoom {
	return &c.CreateRoom{Data: c.CreateRoomData{GameID: "counter", RegionID: "local", Settings: c.RoomSettings{MaxPlayers: 2}}}
}

func TestConcurrentColdStart(t *testing.T) {
	a, power, _ := coldLobby(t)
	a.budget = 100
	var players [64]context.Context
	var wg sync.WaitGroup
	for i := range players {
		_, ctx := newParticipant(t, a)
		players[i] = ctx
		wg.Go(func() {
			err := a.CreateRoom(ctx, coldRequest())
			if err == nil || err.Error() != "engine-starting" {
				t.Errorf("unexpected readiness: %v", err)
			}
		})
	}
	wg.Wait()
	// A repeated placement on the next probe is still one waiting socket.
	last := players[0]
	a.fleet.next = time.Time{}
	if a.CreateRoom(last, coldRequest()) == nil || power.wakes != 1 || len(a.fleet.waiting) != len(players) {
		t.Fatal(power, len(a.fleet.waiting))
	}
	for _, ctx := range players[1:] {
		wg.Go(func() {
			if err := a.presence(ctx, "closed"); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	stale := c.Counter("0")
	check(t, a.ReportPresence(last, &c.ReportPresence{Data: c.ReportPresenceData{State: "closed", Generation: &stale}}))
	if power.cancels != 0 || len(a.fleet.waiting) != 1 {
		t.Fatal("canceled with a player waiting")
	}
	check(t, a.presence(last, "closed"))
	check(t, a.presence(last, "closed"))
	if power.cancels != 1 || len(a.fleet.waiting) != 0 {
		t.Fatal("last departure should cancel once", power)
	}
	_, next := newParticipant(t, a)
	if a.CreateRoom(next, coldRequest()) == nil || power.wakes != 2 {
		t.Fatal("a new arrival must bypass the old cooldown")
	}
}

func TestColdStartOwnership(t *testing.T) {
	a, power, online := coldLobby(t)
	_, host := newParticipant(t, a)
	if a.CreateRoom(host, &c.CreateRoom{}) != invalid || a.JoinRoom(host, &c.JoinRoom{}) == nil || power.wakes != 0 {
		t.Fatal("invalid placements must not wake the Engine")
	}
	_ = a.CreateRoom(host, coldRequest())
	online.Store(true)
	a.fleet.next = time.Time{}
	check(t, a.CreateRoom(host, coldRequest()))
	code := current(host).room.code
	check(t, a.StartSession(host, &c.StartSession{Data: c.StartSessionData{RoomID: code}}))
	// An existing Engine can temporarily fail a probe without granting
	// Inspector ownership of the running game.
	power.running = true
	online.Store(false)
	_, visitor := newParticipant(t, a)
	join := &c.JoinRoom{Data: c.JoinRoomData{RoomID: code, Role: "player", SimulationEncodings: &[]c.SimulationEncoding{"json"}}}
	if err := a.JoinRoom(visitor, join); err == nil || err.Error() != "engine-starting" {
		t.Fatal(err)
	}
	check(t, a.presence(visitor, "closed"))
	check(t, a.presence(host, "closed"))
	if power.cancels != 0 || power.wakes != 2 || len(a.fleet.waiting) != 0 {
		t.Fatal(power)
	}
}

func TestCancelWhileResizeBusy(t *testing.T) {
	a, power, _ := coldLobby(t)
	power.busy = 1
	_, ctx := newParticipant(t, a)
	_ = a.CreateRoom(ctx, coldRequest())
	check(t, a.presence(ctx, "closed"))
	if power.cancels != 2 {
		t.Fatal("missing resize retry")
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
	join.Data.RoomID = host.room.code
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

func TestIgnoreCanceledEngineStillAnswering(t *testing.T) {
	a, power, online := coldLobby(t)
	_, first := newParticipant(t, a)
	_ = a.CreateRoom(first, coldRequest())
	check(t, a.presence(first, "closed"))
	online.Store(true)
	_, next := newParticipant(t, a)
	if err := a.CreateRoom(next, coldRequest()); err == nil || err.Error() != "engine-starting" || current(next).room != nil || power.wakes != 1 {
		t.Fatal("canceled VM accepted a returning player", err)
	}
	online.Store(false)
	a.fleet.next = time.Time{}
	if a.CreateRoom(next, coldRequest()) == nil || power.wakes != 2 {
		t.Fatal("missing replacement wake")
	}
	power.running = true
	online.Store(true)
	a.fleet.next = time.Time{}
	check(t, a.CreateRoom(next, coldRequest()))
	_, third := newParticipant(t, a)
	check(t, a.CreateRoom(third, coldRequest()))
	if power.wakes != 2 {
		t.Fatal("duplicate replacement wake")
	}
}
