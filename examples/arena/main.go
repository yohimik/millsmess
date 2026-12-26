// Star Skiff's backend. The prediction build uses the same game rules.
package main

import (
	"encoding/binary"
	"encoding/json"

	"github.com/staringfun/millsmess/examples/arena/game"
	"github.com/staringfun/millsmess/pkg/session"
	"github.com/staringfun/millsmess/services/engine"
	"github.com/staringfun/millsmess/services/host"
)

func main() {
	host.Main(engine.Register(session.Profile{
		GameID: "skiff", GameBuild: "v1", SchemaHash: "34adc980baff17247afb09a277f4d480",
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
	if len(data) != 4 {
		return
	}
	p := s.ships[seat]
	p.tx, p.ty = game.Target(int(binary.BigEndian.Uint16(data)), int(binary.BigEndian.Uint16(data[2:])))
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
	players := make([]ship, 0, len(v.Players))
	for _, member := range v.Players {
		p := *s.ships[member.Seat]
		p.Player = member
		players = append(players, p)
	}
	data, _ := json.Marshal(struct {
		Node    string
		Epoch   int64
		Players []ship
		Stars   [10][2]int64
	}{v.Node, v.Epoch, players, s.stars})
	return data
}
func (s *skiff) End() {}
