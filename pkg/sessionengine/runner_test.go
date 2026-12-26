package sessionengine_test

import (
	"fmt"
	"slices"
	"testing"

	"github.com/staringfun/millsmess/pkg/session"
	"github.com/staringfun/millsmess/pkg/sessionengine"
)

type game struct{ calls []string }

func (g *game) log(format string, args ...any) {
	g.calls = append(g.calls, fmt.Sprintf(format, args...))
}

func (g *game) Init()                   { g.log("init") }
func (g *game) OnJoin(p session.Player) { g.log("join %s", p.ID) }
func (g *game) OnLeave(seat int)        { g.log("leave %d", seat) }
func (g *game) OnInput(seat int, seq, tick int64, data []byte) {
	g.log("input %d %d %d %s", seat, seq, tick, data)
}
func (g *game) Tick(tick int64) { g.log("tick %d", tick) }
func (g *game) Commit(v session.View) []byte {
	g.log("commit %d", v.Epoch)
	return []byte("snapshot")
}
func (g *game) End() { g.log("end") }

func TestCallbackOrderAndInputOwnership(t *testing.T) {
	g := &game{}
	r := sessionengine.New(g)
	a, b := session.Player{Seat: 0, ID: "a"}, session.Player{Seat: 1, ID: "b"}
	r.Join(a)
	r.Join(b)
	r.Input(1, 1, []byte("second"))
	r.Input(0, 1, []byte("old"))
	payload := []byte("first")
	r.Input(0, 2, payload)
	payload[0] = 'x'
	r.Input(0, 1, []byte("stale"))
	r.Join(a)
	view := session.View{Players: []session.Player{a, b}, Epoch: 1}
	if got := string(r.Step(view)); got != "snapshot" || r.Tick() != 1 || r.Sequence(0) != 2 {
		t.Fatal(got, r.Tick(), r.Sequence(0))
	}
	view.Epoch++
	r.Step(view)
	r.End()
	r.End()
	r.Join(a)
	if r.Step(view) != nil || r.Tick() != 2 {
		t.Fatal("advanced after end")
	}
	want := []string{"init", "join a", "join b", "input 0 2 1 first", "input 1 1 1 second", "tick 1", "commit 1", "tick 2", "commit 2", "end"}
	if !slices.Equal(g.calls, want) {
		t.Fatal(g.calls)
	}
}

func TestSeatReuseAndIndependentSessions(t *testing.T) {
	profile := session.Profile{GameID: "example", GameBuild: "test", SchemaHash: "0123456789abcdef0123456789abcdef", TickRate: 30, MaxPlayers: 1}
	m := sessionengine.Register(profile, func() session.Session { return &game{} })
	left, right := m.NewRunner(), m.NewRunner()
	player := session.Player{ID: "first"}
	left.Join(player)
	right.Join(player)
	left.Input(0, 9, []byte("discard"))
	left.Leave(0)
	left.Leave(0)
	left.Input(0, 10, []byte("late"))
	if left.Sequence(0) != 0 {
		t.Fatal("input retained after leave")
	}
	player.ID = "replacement"
	left.Join(player)
	left.Input(0, 1, []byte("new"))
	if left.Sequence(0) != 1 || right.Sequence(0) != 0 {
		t.Fatal("seat state leaked")
	}
	left.End()
	if right.Step(session.View{Players: []session.Player{{ID: "first"}}}) == nil || right.Tick() != 1 {
		t.Fatal("second session stopped")
	}
	right.End()
}
