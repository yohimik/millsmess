// Star Skiff's backend. The prediction build uses the same game rules.
package main

import (
	"sort"

	"github.com/yohimik/millsmess/examples/arena/game"
	"github.com/yohimik/millsmess/pkg/session"
	"github.com/yohimik/millsmess/services/engine"
)

func main() {
	engine.Main(engine.Register(session.Profile{SimulationEncoding: "binary", SessionTransport: true, InputIdleSeconds: 120,
		GameID: "skiff", GameBuild: "v2", SchemaHash: "39a2e8b3eaf34c9aba49c874038f6302",
		MaxPlayers: 6, TickRate: 30,
	}, func() session.Session { return &skiff{} }))
}

type ship struct {
	session.Player
	X, Y, Score int
	tx, ty      int
}

type skiff struct {
	ships [6]*ship
	stars [10][2]int64
}

func (s *skiff) Init() {
	for i := range s.stars {
		s.stars[i] = game.Star(i)
	}
}
func (s *skiff) OnJoin(p session.Player) {
	x, y := 360+(p.Seat%3)*120, 200+(p.Seat/3)*130
	s.ships[p.Seat] = &ship{Player: p, X: x, Y: y, tx: x, ty: y}
}
func (s *skiff) OnLeave(seat int) { s.ships[seat] = nil }
func (s *skiff) OnInput(seat int, _, _ int64, data []byte) {
	if len(data) != 3 || data[2] > 15 {
		return
	}
	p := s.ships[seat]
	p.tx, p.ty = game.Target(game.XY(data))
}
func (s *skiff) Tick(tick int64) {
	for _, p := range s.ships {
		if p == nil {
			continue
		}
		p.X, p.Y = game.Step(p.X, p.Y, p.tx, p.ty)
		for i, star := range s.stars {
			if game.Hit(p.X, p.Y, int(star[0]), int(star[1])) {
				p.Score++
				s.stars[i] = game.Star(i + int(tick) + 11)
			}
		}
	}
}
func (s *skiff) Commit(v session.View) []byte {
	b := game.Board{Node: v.Node}
	for _, member := range v.Players {
		p := s.ships[member.Seat]
		b.Players = append(b.Players, game.Pilot{Seat: member.Seat, ID: member.ID, Camera: member.Camera, X: p.X, Y: p.Y, Score: p.Score})
	}
	sort.Slice(b.Players, func(i, j int) bool { return b.Players[i].Seat < b.Players[j].Seat })
	for _, star := range s.stars {
		b.Stars = append(b.Stars, [2]int{int(star[0]), int(star[1])})
	}
	return game.Pack(b)
}
func (s *skiff) End() {}
