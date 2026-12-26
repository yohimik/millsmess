package engine

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	c "github.com/staringfun/millsmess/pkg/contracts"
	"github.com/staringfun/millsmess/pkg/ports"
	"github.com/staringfun/millsmess/pkg/session"
	"github.com/staringfun/millsmess/pkg/sessionengine"
)

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func testGame() sessionengine.Module {
	return Register(session.Profile{GameID: "counter", GameBuild: "test", SchemaHash: "0123456789abcdef0123456789abcdef", TickRate: 30, MaxPlayers: 8}, func() session.Session { return &empty{} })
}

type empty struct{ session.Session }

func (*empty) Init() {}

type store struct {
	ports.Handoff
	refused bool
}

func (s *store) Place(context.Context, string, string, string) error { return nil }

func (s *store) Refuse(context.Context, string) error { s.refused = true; return nil }

func (s *store) Room(ctx context.Context, key string) (string, error) { return "", ctx.Err() }

func (s *store) Take(ctx context.Context, region, key string) ([]byte, error) {
	return []byte("{}"), ctx.Err()
}

func TestPlacement(t *testing.T) {
	db := &store{}
	module := testGame()
	w := &node{id: "us-1", region: "us", store: db, profile: module.Describe(), runner: sessionengine.NewPool(module, nil).NewWorker("us-1", 1)}
	ctx := t.Context()
	if w.PlaceSession(ctx, &c.PlaceSession{}) != ErrRejected || w.SyncRoomMember(ctx, &c.SyncRoomMember{}) != ErrRejected {
		t.Fatal("expired command")
	}
	expires := c.Timestamp(time.Now().Add(time.Minute).UTC().Format("2006-01-02T15:04:05.000Z"))
	role := c.Role("player")
	member := &c.SyncRoomMember{RegionID: "us", ExpiresAt: expires, Data: c.SyncRoomMemberData{Role: &role, Action: "join", RoomID: "unknown"}}
	if w.SyncRoomMember(ctx, member) != ErrRejected {
		t.Fatal("missing placement")
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if w.SyncRoomMember(cancelled, member) != context.Canceled {
		t.Fatal("store failure")
	}
	r := httptest.NewRequest("GET", "/session", nil)
	w.link(ctx, nil, r, nil)
	r.Header.Set("X-Mme-Connection", "demo")
	r.Header.Set("X-Mme-Ticket", "demo")
	w.link(ctx, nil, r, nil)
	w.link(cancelled, nil, r, nil)
	m := &c.PlaceSession{RegionID: "us", MessageID: "one", ExpiresAt: expires, Data: c.PlaceSessionData{RoomID: "room", SessionID: "game", EngineID: "us-1", Mode: "allocate", Profile: c.GameProfile{GameID: "counter", GameBuild: "different", TickRate: 30, SendRate: 30, SimulationEncoding: "json", MaxPlayers: 2}}}
	if w.PlaceSession(ctx, m) != ErrRejected {
		t.Fatal("unregistered build")
	}
	m.Data.Profile.GameBuild = "test"
	check(t, w.PlaceSession(ctx, m))
	check(t, w.PlaceSession(ctx, m))
	m.Data.SessionID = "another"
	if w.PlaceSession(ctx, m) != ErrRejected {
		t.Fatal("session replaced")
	}
	m.Data.RoomID = "other"
	check(t, w.PlaceSession(ctx, m))
	if !db.refused {
		t.Fatal("missing negative confirmation")
	}
}

func TestSettings(t *testing.T) {
	ctx := t.Context()
	if run(ctx, nil, sessionengine.Module{}) == nil {
		t.Fatal("missing game")
	}
	t.Setenv("REGION", "bad")
	if _, err := NewServer(ctx, testGame(), FromEnv()); err == nil {
		t.Fatal("bad region")
	}
	t.Setenv("REGION", "us")
	t.Setenv("REDIS_ADDR", "")
	if _, err := NewServer(ctx, testGame(), FromEnv()); err == nil {
		t.Fatal("missing Redis")
	}
	t.Setenv("WS_DRIVER", "bad")
	if _, err := NewServer(ctx, testGame(), FromEnv()); err == nil {
		t.Fatal("bad driver")
	}
	for _, tc := range []struct {
		class, limit string
		want         int
	}{{"bad", "2", 0}, {"large", "32", 32}, {"medium", "256", 256}, {"small", "65", 0}, {"small", "0", 0}, {"", "oops", 0}, {"small", "1", 1}} {
		t.Setenv("MILLSMESS_PLACEMENT_CAPACITY_CLASS", tc.class)
		t.Setenv("MILLSMESS_ENGINE_MAX_SESSIONS", tc.limit)
		got, err := FromEnv().sessionLimit()
		if got != tc.want || (err != nil) != (tc.want == 0) {
			t.Fatal(tc, got, err)
		}
		if tc.want == 0 {
			if _, err := NewServer(ctx, testGame(), FromEnv()); err == nil {
				t.Fatal("invalid limit accepted")
			}
		}
	}
}

func TestClassLimits(t *testing.T) {
	for class, want := range map[string]int{"": 64, "small": 64, "medium": 256} {
		got, err := (Config{CapacityClass: class}).sessionLimit()
		if got != want || err != nil {
			t.Fatalf("%s got %d, %v", class, got, err)
		}
	}
	if _, err := (Config{CapacityClass: "large"}).sessionLimit(); err == nil {
		t.Fatal("unmeasured large engine")
	}
	if _, err := NewServer(t.Context(), sessionengine.Module{}, Config{}); err == nil {
		t.Fatal("unregistered module")
	}
}
