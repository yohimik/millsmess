//go:build !tinygo

package main

import (
	"encoding/binary"
	"encoding/json"

	"github.com/yohimik/millsmess/pkg/session"
	"github.com/yohimik/millsmess/services/engine"
)

func main() {
	engine.Main(engine.Register(session.Profile{
		GameID: "stare", GameBuild: "v1", SchemaHash: "bacf2df14cbd6535e1332151b2157321",
		TickRate: 60, MaxPlayers: 2, MatchPairs: true, RTCInput: true,
	}, func() session.Session { return &contest{} }))
}

type player struct {
	session.Player
	Progress uint32
	Status   int32
	last     int64
}
type contest struct {
	Players [2]*player
	Start   int64
	Finish  int64
	Winner  string
	Reason  string
}

func (s *contest) Init()                   { *s = contest{} }
func (s *contest) OnJoin(p session.Player) { s.Players[p.Seat] = &player{Player: p, Status: missing} }
func (s *contest) OnLeave(seat int) {
	s.Players[seat] = nil
	if other := s.Players[1-seat]; other != nil && s.Reason == "" {
		s.Winner = other.ID
		s.Reason = "left"
	}
}
func (s *contest) OnInput(seat int, _, tick int64, data []byte) {
	if len(data) != 4 || s.Reason != "" {
		return
	}
	p := s.Players[seat]
	p.last = tick
	p.Status = classify(binary.BigEndian.Uint32(data))
	if s.Start == 0 {
		p.Progress = predict(p.Progress, uint32(tick), p.Status)
	}
}
func (s *contest) Tick(tick int64) {
	if s.Reason != "" {
		return
	}
	verified := 0
	for seat, p := range s.Players {
		if p == nil {
			continue
		}
		if tick-p.last > window {
			p.Status = missing
			p.Progress = 0
		}
		if s.Start == 0 {
			if p.Progress == ready && p.Status == open {
				verified++
			}
			continue
		}
		if p.Status != open {
			if s.Finish == tick {
				s.Winner = ""
				s.Reason = "draw"
				return
			}
			s.Finish = tick
			s.Winner = s.Players[1-seat].ID
			s.Reason = [...]string{"", "blink", "lost", "distance", "multiple"}[p.Status]
		}
	}
	if verified == 2 {
		s.Start = tick
	}
}
func (s *contest) Commit(v session.View) []byte {
	for _, p := range v.Players {
		s.Players[p.Seat].Camera = p.Camera
	}
	data, _ := json.Marshal(s)
	return data
}
func (s *contest) End() { s.Init() }
