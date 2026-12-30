package engine

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	c "github.com/yohimik/millsmess/pkg/contracts"
	"github.com/yohimik/millsmess/pkg/ports"
	"github.com/yohimik/millsmess/pkg/sessionengine"
)

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

type store struct {
	ports.AdmissionRepository
	refused bool
}

func (s *store) Place(context.Context, c.SessionID, c.RoomID, c.MessageID) error { return nil }

func (s *store) Refuse(context.Context, c.MessageID) error { s.refused = true; return nil }

func (s *store) Room(ctx context.Context, key c.SessionID) (c.RoomID, error) { return "", ctx.Err() }

func (s *store) Take(ctx context.Context, region c.RegionID, key c.ConnectionID) (*c.SyncRoomMember, error) {
	return &c.SyncRoomMember{}, ctx.Err()
}

func TestPlacement(t *testing.T) {
	db := &store{}
	module := testGame()
	w := newPool(module, nil).newWorker("us-1", 1)
	w.region, w.placements, w.admissions = "us", db, db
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

func TestEngineEnvironment(t *testing.T) {
	t.Setenv("MILLSMESS_RECORDING_CONFIG", "/config/recording.json")
	t.Setenv("MILLSMESS_GAME_ADDR", ":43000")
	t.Setenv("MILLSMESS_GAME_PUBLIC", "game:43000")
	t.Setenv("MILLSMESS_ICE_ADDR", ":42000")
	t.Setenv("MILLSMESS_ICE_IP", "192.0.2.1")
	t.Setenv("REDIS_ADDR", "redis:6379")
	t.Setenv("MILLSMESS_NAMESPACE", "classroom")
	cfg := FromEnv()
	if cfg.RecordingFile != "/config/recording.json" || cfg.NativeAddr != ":43000" || cfg.NativePublic != "game:43000" ||
		cfg.ICEAddr != ":42000" || cfg.ICEIP != "192.0.2.1" || cfg.Backends.Redis != "redis:6379" || cfg.Backends.QueueConfig.Namespace != "classroom" {
		t.Fatal("incorrect Engine environment mapping")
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
	}{{"bad", "2", 0}, {"large", "32", 32}, {"medium", "256", 256}, {"small", "65", 0}, {"small", "0", 0}, {"", "oops", 0}, {"small", "", 0}, {"small", "08", 8}, {"small", "0x10", 0}, {"small", "1", 1}} {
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
