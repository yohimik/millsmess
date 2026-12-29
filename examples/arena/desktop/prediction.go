package main

import (
	"math"
	"time"

	"github.com/yohimik/millsmess/examples/arena/game"
)

// Terminals report presses and repeats, but generally no releases. Bridge
// the initial repeat delay, then keep the coast short when repeats end.
type keyboard struct {
	dx, dy int
	last   time.Time
}

func (k *keyboard) aim(now time.Time, p *prediction, dx, dy int) (int, int) {
	distance := 96
	if dx == k.dx && dy == k.dy && now.Sub(k.last) < 550*time.Millisecond {
		distance = 24
	}
	k.dx, k.dy, k.last = dx, dy, now
	return p.x + dx*distance, p.y + dy*distance
}

// A destination persists across simulation ticks. Its sequence acknowledges
// the command, not every local step taken towards that destination.
type move struct {
	seq    uint32
	tx, ty int
	x, y   int
}

type prediction struct {
	move
	tick, ack uint32
	arrival   uint32
	history   []move
}

func (p *prediction) steer(x, y int) {
	p.seq++
	p.arrival = 0
	p.tx, p.ty = game.Target(x, y)
}

func (p *prediction) advance() {
	if p.seq == 0 || p.x == p.tx && p.y == p.ty {
		return
	}
	p.x, p.y = game.Step(p.x, p.y, p.tx, p.ty)
	if len(p.history) == 96 {
		p.history = p.history[1:]
	}
	p.history = append(p.history, p.move)
}

func (p *prediction) reconcile(tick, ack uint32, x, y int) {
	if tick <= p.tick || ack < p.ack {
		return
	}
	p.tick, p.ack = tick, ack
	// A coalesced or dropped input can put the server a few steps behind
	// our stop. Allow it time to finish the same course before correcting.
	if p.seq > 0 && p.x == p.tx && p.y == p.ty {
		if ack < p.seq {
			return
		}
		if p.arrival == 0 {
			p.arrival = tick + uint32(math.Ceil(math.Hypot(float64(x-p.tx), float64(y-p.ty))/7))
		}
		if tick < p.arrival && (x != p.tx || y != p.ty) {
			return
		}
	}
	// Match a delayed snapshot to the exact step, including when several
	// ticks share one click. On a correction replay only unacknowledged input.
	for len(p.history) > 0 && p.history[0].seq <= ack {
		step := p.history[0]
		p.history = p.history[1:]
		if step.seq == ack && step.x == x && step.y == y {
			return
		}
	}
	p.x, p.y = x, y
	for i := range p.history {
		step := &p.history[i]
		p.x, p.y = game.Step(p.x, p.y, step.tx, step.ty)
		step.x, step.y = p.x, p.y
	}
}

// Keep presentation separate from simulation. A normal step displays in full.
// Catch up a little faster after a correction or a burst of remote snapshots.
type display [6]game.Pilot

func (d *display) frame(b board, me string, local *prediction) board {
	out := b
	out.Players = make([]game.Pilot, 0, len(b.Players))
	for _, pilot := range b.Players {
		if pilot.ID == me {
			pilot.X, pilot.Y = local.x, local.y
		}
		last := d[pilot.Seat]
		if last.ID == pilot.ID {
			x, y := game.Step(last.X, last.Y, pilot.X, pilot.Y)
			pilot.X = x + min(2, max(-2, pilot.X-x))
			pilot.Y = y + min(2, max(-2, pilot.Y-y))
		}
		d[pilot.Seat] = pilot
		out.Players = append(out.Players, pilot)
	}
	return out
}

// Present halfway between simulation steps without advancing the game clock.
func halfway(prev, next board) board {
	out := next
	out.Players = append([]game.Pilot(nil), next.Players...)
	for i, p := range out.Players {
		for _, q := range prev.Players {
			if p.ID == q.ID {
				out.Players[i].X = (q.X + p.X) / 2
				out.Players[i].Y = (q.Y + p.Y) / 2
				break
			}
		}
	}
	return out
}
