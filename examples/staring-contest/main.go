//go:build !tinygo

package main

import (
	"encoding/binary"

	"github.com/yohimik/millsmess/pkg/session"
	"github.com/yohimik/millsmess/services/engine"
)

func main() {
	engine.Main(engine.Register(session.Profile{
		GameID: "stare", GameBuild: "v2", SchemaHash: "b2b304b87fda4625a5a9747ca5c81af3",
		TickRate: 60, MaxPlayers: 2, MatchPairs: true, SimulationEncoding: "binary",
	}, func() session.Session { return &contest{} }))
}

type player struct {
	session.Player
	Progress                uint32
	LeftBlinks, RightBlinks uint32
	Status                  int32
	last                    int64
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
	if s.Start != 0 && p.Status != open {
		return
	}
	p.last = tick
	next := classify(binary.BigEndian.Uint32(data))
	if (next == blink || next == leftBlink) && p.Status != blink && p.Status != leftBlink {
		p.LeftBlinks++
	}
	if (next == blink || next == rightBlink) && p.Status != blink && p.Status != rightBlink {
		p.RightBlinks++
	}
	p.Status = next
	if s.Start == 0 {
		p.Progress = predict(p.Progress, uint32(tick), p.Status)
	}
}
func (s *contest) Tick(tick int64) {
	if s.Reason != "" {
		if s.Finish == 0 {
			s.Finish = tick
		}
		return
	}
	verified := 0
	for seat, p := range s.Players {
		if p == nil {
			continue
		}
		if tick-p.last > staleTicks {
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
			s.Reason = [...]string{"", "blink", "lost", "distance", "multiple", "blink", "blink"}[p.Status]
		}
	}
	if verified == 2 {
		s.Start = tick
	}
}

// Each seat occupies one byte. Never replicate the sample timestamp, input
// sequence, camera ID or running clock. Only the result needs elapsed ticks.
func (s *contest) Commit(v session.View) []byte {
	data := make([]byte, 7)
	for _, p := range v.Players {
		player := s.Players[p.Seat]
		value := byte(player.Progress&15) | 0x10
		if p.Camera != "" {
			value |= 0x20
		}
		data[p.Seat] = value
	}
	if s.Start != 0 {
		data[2] = 1
	}
	if s.Reason != "" {
		for code, reason := range [...]string{"", "", "blink", "lost", "distance", "multiple", "draw", "left"} {
			if s.Reason == reason {
				data[2] = byte(code)
			}
		}
		if p := s.Players[1]; p != nil && s.Winner == p.ID {
			data[2] |= 0x80
		}
		if s.Start != 0 && s.Finish > s.Start {
			binary.BigEndian.PutUint32(data[3:], uint32(s.Finish-s.Start))
		}
	}
	return data
}
func (s *contest) End() { s.Init() }
