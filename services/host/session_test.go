package host

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/staringfun/millsmess/pkg/session"
	"github.com/staringfun/millsmess/services/engine"
)

// A different game keeps the host tests independent of all example imports.
const hash = "0123456789abcdef0123456789abcdef"

var testGame = engine.Register(session.Profile{GameID: "counter", GameBuild: "test", SchemaHash: hash, TickRate: 30, MaxPlayers: 8}, func() session.Session { return &counter{} })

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

func (*counter) Init()                                 {}
func (*counter) OnJoin(session.Player)                 {}
func (*counter) OnLeave(int)                           {}
func (s *counter) OnInput(_ int, _, _ int64, b []byte) { s.n += int(b[0]) }
func (*counter) Tick(int64)                            {}
func (s *counter) Commit(v session.View) []byte {
	snap := snapshot{Node: v.Node}
	for _, p := range v.Players {
		snap.Players = append(snap.Players, record{p, s.n})
	}
	b, _ := json.Marshal(snap)
	return b
}
func (s *counter) End() { s.ended = true }
func testLocal(ctx context.Context, n int, video bool) (*runtime, error) {
	return local(ctx, n, video, testGame)
}
func testRun(ctx context.Context, args []string) error { return run(ctx, args, testGame) }

func TestStockAndGameProfiles(t *testing.T) {
	file := filepath.Join(t.TempDir(), "profile.json")
	args := []string{"-role", "inspector", "-profile", file}
	stock := engine.Module{}
	for _, args := range [][]string{args, {"-export-profile", file}, {"-role", "engine"}, {"-role", "local"}} {
		if run(t.Context(), args, stock) == nil {
			t.Fatal("missing build or profile", args)
		}
	}
	for _, raw := range []string{"{", "{}"} {
		check(t, os.WriteFile(file, []byte(raw), 0644))
		if run(t.Context(), args, stock) == nil {
			t.Fatal(raw)
		}
	}
	check(t, testRun(t.Context(), []string{"-export-profile", file}))
	t.Setenv("REDIS_ADDR", "")
	if run(t.Context(), args, stock) != invalid {
		t.Fatal("expected backend configuration check")
	}
}
