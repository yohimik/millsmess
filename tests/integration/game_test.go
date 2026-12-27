package integration_test

import (
	"crypto/rand"
	"encoding/json"
	"time"

	c "github.com/yohimik/millsmess/pkg/contracts"
	"github.com/yohimik/millsmess/pkg/session"
	"github.com/yohimik/millsmess/pkg/sessionengine"
	"github.com/yohimik/millsmess/services/engine"
)

const hash = "0123456789abcdef0123456789abcdef"

func testGame() sessionengine.Module {
	return engine.Register(session.Profile{SimulationEncoding: "json", GameID: "counter", GameBuild: "test", SchemaHash: hash, TickRate: 30, MaxPlayers: 8}, func() session.Session { return &counter{} })
}

type counter struct {
	n int
}

type record struct {
	session.Player
	X int
}

type snapshot struct {
	Node    string
	Players []record
}

func (*counter) Init() {}

func (*counter) OnJoin(session.Player) {}

func (*counter) OnLeave(int) {}

func (s *counter) OnInput(_ int, _, _ int64, b []byte) { s.n += int(b[0]) }

func (*counter) Tick(int64) {}

func (s *counter) Commit(v session.View) []byte {
	snap := snapshot{Node: v.Node}
	for _, p := range v.Players {
		snap.Players = append(snap.Players, record{p, s.n})
	}
	b, _ := json.Marshal(snap)
	return b
}

func (s *counter) End() {}

func id() c.ID { return c.ID(rand.Text()) }

func now() c.Timestamp { return c.Timestamp(time.Now().UTC().Format("2006-01-02T15:04:05.000Z")) }
