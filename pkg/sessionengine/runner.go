// Package sessionengine drives one game session at a time under caller control.
package sessionengine

import (
	"bytes"

	"github.com/yohimik/millsmess/pkg/session"
)

// Runner drives the callbacks of one session object.
// The caller owns scheduling and must serialize access to a Runner.
type Runner struct {
	game   session.Session
	tick   int64
	inputs map[int]*sample
}

type sample struct {
	sequence int64
	pending  []byte
}

// New initializes a fresh session object and takes ownership of it.
func New(game session.Session) *Runner {
	game.Init()
	return &Runner{game: game, inputs: make(map[int]*sample)}
}

// Join activates a seat. A duplicate join leaves its pending input intact.
func (r *Runner) Join(player session.Player) {
	if r.game == nil || r.inputs[player.Seat] != nil {
		return
	}
	r.inputs[player.Seat] = &sample{}
	r.game.OnJoin(player)
}

// Leave discards unprocessed input so a new occupant starts with a clean seat.
func (r *Runner) Leave(seat int) {
	if r.inputs[seat] == nil {
		return
	}
	delete(r.inputs, seat)
	r.game.OnLeave(seat)
}

// Input keeps the newest sample per seat. The caller can reuse payload on return.
func (r *Runner) Input(seat int, sequence int64, payload []byte) {
	s := r.inputs[seat]
	if s == nil || sequence <= s.sequence {
		return
	}
	s.sequence = sequence
	s.pending = bytes.Clone(payload)
}

// Sequence returns the newest accepted input sequence for this seat.
func (r *Runner) Sequence(seat int) int64 {
	if s := r.inputs[seat]; s != nil {
		return s.sequence
	}
	return 0
}

func (r *Runner) Tick() int64 { return r.tick }

// Step applies pending input in roster order, advances one tick and commits
// the game snapshot. The caller supplies the current view of active players.
func (r *Runner) Step(view session.View) []byte {
	if r.game == nil {
		return nil
	}
	r.tick++
	for _, player := range view.Players {
		s := r.inputs[player.Seat]
		if s != nil && s.pending != nil {
			r.game.OnInput(player.Seat, s.sequence, r.tick, s.pending)
			s.pending = nil
		}
	}
	r.game.Tick(r.tick)
	return r.game.Commit(view)
}

// End releases the session once and rejects further callbacks.
func (r *Runner) End() {
	if r.game == nil {
		return
	}
	r.game.End()
	r.inputs = nil
	r.game = nil
}

// Channels returns the game's optional per-seat callbacks while the session is live.
func (r *Runner) Channels() session.Channels {
	channels, _ := r.game.(session.Channels)
	return channels
}
