package main

import "github.com/yohimik/millsmess/examples/arena/game"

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
	history   []move
}

func (p *prediction) steer(x, y int) {
	p.seq++
	p.tx, p.ty = game.Target(x, y)
}

func (p *prediction) advance() {
	if p.seq == 0 || p.x == p.tx && p.y == p.ty {
		return
	}
	p.x, p.y = game.Step(p.x, p.y, p.tx, p.ty)
	if len(p.history) == 32 {
		p.history = p.history[1:]
	}
	p.history = append(p.history, p.move)
}

func (p *prediction) reconcile(tick, ack uint32, x, y int) {
	if tick <= p.tick || ack < p.ack {
		return
	}
	p.tick, p.ack = tick, ack
	// Match a delayed snapshot to the exact step, including when several
	// ticks share one click. On a correction replay only unacknowledged input.
	for len(p.history) > 0 && p.history[0].seq <= ack {
		step := p.history[0]
		p.history = p.history[1:]
		if step.seq == ack && step.x == x && step.y == y {
			break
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
