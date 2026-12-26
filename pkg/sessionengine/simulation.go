package sessionengine

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"slices"
	"strconv"
	"sync"
	"time"

	c "github.com/staringfun/millsmess/pkg/contracts"
	"github.com/staringfun/millsmess/pkg/session"
)

type participant struct {
	ID      c.ID
	Seat    int
	Camera  string
	input   int64
	pending []byte
	peer    *peer
}

func (p *participant) member() session.Player {
	return session.Player{ID: string(p.ID), Seat: p.Seat, Camera: p.Camera}
}

func (w *Worker) seat(p *peer, m *c.SyncRoomMember) error {
	r := p.room
	if r.closing || len(r.players) >= r.limit || m.OwnerEpoch != count(r.epoch) || m.Fence != p.generation || m.Data.SessionID != r.session || m.Data.PlayerID != p.Player || r.node.Load() != w {
		return denied
	}
	reserveSeat(r, p)
	return nil
}

func reserveSeat(r *room, p *peer) {
	seat := 0
	for slices.ContainsFunc(r.players, func(x *participant) bool { return x.Seat == seat }) {
		seat++
	}
	p.player = &participant{ID: p.Player, Seat: seat, peer: p}
	r.players = slices.Insert(r.players, seat, p.player)
}

func (w *Worker) Attach(ctx context.Context, m *c.Attach) error {
	p := current(ctx)
	r := p.room
	r.mu.Lock()
	defer r.mu.Unlock()
	d := m.Data
	if r.game == nil || p.attached || d.Protocol != 1 || !slices.Contains(d.Supported, int64(1)) || d.Ticket == nil || *d.Ticket != p.ticket || time.Now().After(p.deadline) || string(d.SchemaHash) != w.profile.SchemaHash || !slices.Contains(d.SimulationEncodings, "json") {
		return denied
	}
	p.attached = true
	r.game.OnJoin(p.player.member())
	var roster []c.SessionPlayer
	for _, pl := range r.players {
		seat := int64(pl.Seat)
		roster = append(roster, c.SessionPlayer{PlayerID: pl.ID, Seat: &seat, Role: "player", Host: pl.ID == r.owner, Generation: "1", JoinedAtTick: "0"})
	}
	ack := c.AttachAckData{RequestID: m.MessageID, Protocol: 1, OwnerEpoch: count(r.epoch), Generation: "1", ServerTick: count(r.tick), TickRate: int64(w.profile.TickRate), SendRate: int64(w.profile.TickRate), SimulationEncoding: "json", SnapshotSchemaHash: c.Digest(w.profile.SchemaHash), SyncModel: "server-authoritative", Role: "predicted", Seed: "1", Roster: roster, Options: "AA==", ResumeToken: rand.Text()}
	for _, lane := range []c.Lane{"reliable-ordered", "reliable-unordered", "unreliable-sequenced"} {
		ack.Lanes = append(ack.Lanes, c.LaneBinding{Lane: lane, Mtu: 1200, Transport: "websocket"})
	}
	p.output = c.AttachAck{MessageID: id(), Type: "AttachAck", Version: c.ProtocolVersion, OccurredAt: now(), CorrelationID: m.CorrelationID, Data: ack}
	return nil
}

func (w *Worker) InputFrame(ctx context.Context, m *c.InputFrame) error {
	p := current(ctx)
	if !p.attached || m.Generation != "1" || len(m.Data.Entries) != 1 {
		return invalid
	}
	payload, err := base64.StdEncoding.DecodeString(string(m.Data.Entries[0].Payload))
	if err != nil || len(payload) == 0 {
		return invalid
	}
	seq, err := strconv.ParseInt(string(m.Sequence), 10, 64)
	if err != nil || seq <= 0 {
		return invalid
	}
	p.room.mu.Lock()
	defer p.room.mu.Unlock()
	x := p.player
	if seq > x.input {
		x.input = seq
		x.pending = payload
	}
	return nil
}

func (r *room) step(w *Worker) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.node.Load() != w || r.game == nil {
		return
	}
	r.tick++
	view := session.View{Node: w.id, Epoch: r.epoch}
	for _, p := range r.players {
		if !p.peer.attached {
			continue
		}
		view.Players = append(view.Players, p.member())
		if p.pending != nil {
			r.game.OnInput(p.Seat, p.input, r.tick, p.pending)
			p.pending = nil
		}
	}
	r.game.Tick(r.tick)
	payload := r.game.Commit(view)
	if len(view.Players) == 0 {
		return
	}
	frame := c.StateUpdate{Lane: "reliable-unordered", Kind: "StateUpdate", Generation: "1", Sequence: count(r.tick), Tick: count(r.tick), Data: c.StateUpdateData{PartCount: 1, Payload: c.Bytes(base64.StdEncoding.EncodeToString(payload))}}
	for _, p := range r.players {
		if !p.peer.attached {
			continue
		}
		frame.Ack = c.StateAck{AckSequence: count(p.input), AckInputSequence: count(p.input)}
		raw, _ := json.Marshal(frame)
		select {
		case p.peer.updates <- raw:
		default:
		} // slow peers cannot stall the tick
	}
}

// Placements that never receive an attachment expire with the handoff index.
func (w *Worker) expire(now time.Time) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, r := range w.Pool.rooms {
		if r.owner == "" && !now.Before(r.pendingUntil) {
			r.mu.Lock()
			w.remove(r)
			r.mu.Unlock()
		}
	}
}

// Run allows different rooms to tick in parallel. Each room has at most one
// in-flight tick, so a slow game cannot build a backlog or stall other games.
func (w *Worker) Run(ctx context.Context) {
	var running sync.WaitGroup
	defer running.Wait()
	ticker := time.NewTicker(time.Second / time.Duration(w.profile.TickRate))
	defer ticker.Stop()
	sweep := time.NewTicker(time.Minute)
	defer sweep.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-sweep.C:
			w.expire(now)
		case <-ticker.C:
			w.rooms.Range(func(k, _ any) bool {
				r := k.(*room)
				if r.ticking.CompareAndSwap(false, true) {
					running.Go(func() {
						defer r.ticking.Store(false)
						r.step(w)
					})
				}
				return true
			})
		}
	}
}
