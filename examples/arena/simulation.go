package main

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
	"github.com/staringfun/millsmess/examples/arena/game"
	"github.com/staringfun/millsmess/services/engine"
)

type point [2]int
type pilot struct {
	ID          c.ID
	Seat        int
	X, Y, Score int
	Camera      string
	x, y        int
	input       int64
	peer        *peer
}
type worker struct {
	engine.EmptyHandlers
	*arena
	id      string
	service *engine.Service
	load    int // room overhead plus occupied seats, guarded by arena.mu
	rooms   sync.Map
}
type snapshot struct {
	Node    string
	Epoch   int64
	Players []*pilot
	Stars   [10]point
}

func reserveSession(w *worker, r *room, session c.ID) {
	r.session = session
	r.epoch = 1
	r.node.Store(w)
	w.load++
	w.rooms.Store(r, true)
}
func (w *worker) PlaceSession(ctx context.Context, m *c.PlaceSession) error {
	r := current(ctx).room
	reserveSession(w, r, m.Data.SessionID)
	return w.ins.PlacementReply.Publish(ctx, &c.PlacementReply{
		MessageID: id(), CorrelationID: m.CorrelationID, Type: "PlacementReply", Version: c.ProtocolVersion, OccurredAt: now(), RegionID: "local", ProducerID: c.ID(w.id), ProducerIncarnation: "1", Key: m.Key, ExpiresAt: m.ExpiresAt, OwnerEpoch: m.OwnerEpoch,
		Data: c.PlacementReplyData{RequestID: m.MessageID, SessionID: r.session, EngineID: c.ID(w.id), Accepted: true}})
}
func (w *worker) SyncRoomMember(ctx context.Context, m *c.SyncRoomMember) error {
	p := current(ctx)
	r := p.room
	if m.OwnerEpoch != count(r.epoch) || m.Fence != p.generation || m.Data.SessionID != r.session || m.Data.PlayerID != p.Player || r.node.Load() != w {
		return denied
	}
	reserveSeat(w, r, p)
	return nil
}
func reserveSeat(w *worker, r *room, p *peer) {
	seat := 0
	for slices.ContainsFunc(r.pilots, func(x *pilot) bool { return x.Seat == seat }) {
		seat++
	}
	x := 360 + (seat%3)*120
	y := 200 + (seat/3)*130
	p.player = &pilot{ID: p.Player, Seat: seat, X: x, Y: y, x: x, y: y, peer: p}
	r.pilots = append(r.pilots, p.player)
	w.load++
}
func (w *worker) Attach(ctx context.Context, m *c.Attach) error {
	p := current(ctx)
	r := p.room
	r.mu.Lock()
	defer r.mu.Unlock()
	d := m.Data
	if p.attached || d.Protocol != 1 || !slices.Contains(d.Supported, int64(1)) || d.Ticket == nil || *d.Ticket != p.ticket || time.Now().After(p.deadline) || d.SchemaHash != hash || !slices.Contains(d.SimulationEncodings, "json") {
		return denied
	}
	p.attached = true
	var roster []c.SessionPlayer
	for _, pl := range r.pilots {
		seat := int64(pl.Seat)
		roster = append(roster, c.SessionPlayer{PlayerID: pl.ID, Seat: &seat, Role: "player", Host: pl.ID == r.owner, Generation: "1", JoinedAtTick: "0"})
	}
	ack := c.AttachAckData{RequestID: m.MessageID, Protocol: 1, OwnerEpoch: count(r.epoch), Generation: "1", ServerTick: count(r.tick), TickRate: 30, SendRate: 30, SimulationEncoding: "json", SnapshotSchemaHash: hash, SyncModel: "server-authoritative", Role: "predicted", Seed: "1", Roster: roster, Options: "AA==", ResumeToken: rand.Text()}
	for _, lane := range []c.Lane{"reliable-ordered", "reliable-unordered", "unreliable-sequenced"} {
		ack.Lanes = append(ack.Lanes, c.LaneBinding{Lane: lane, Mtu: 1200, Transport: "websocket"})
	}
	p.output = c.AttachAck{MessageID: id(), Type: "AttachAck", Version: c.ProtocolVersion, OccurredAt: now(), CorrelationID: m.CorrelationID, Data: ack}
	return nil
}

func (w *worker) InputFrame(ctx context.Context, m *c.InputFrame) error {
	p := current(ctx)
	if !p.attached || m.Generation != "1" || len(m.Data.Entries) != 1 {
		return invalid
	}
	target, err := base64.StdEncoding.DecodeString(string(m.Data.Entries[0].Payload))
	if err != nil || len(target) != 4 {
		return invalid
	}
	seq, _ := strconv.ParseInt(string(m.Sequence), 10, 64)
	p.room.mu.Lock()
	defer p.room.mu.Unlock()
	x := p.player
	if seq > x.input {
		x.input = seq
		x.x, x.y = game.Target(int(target[0])*256+int(target[1]), int(target[2])*256+int(target[3]))
	}
	return nil
}
func star(i int) point { s := game.Star(i); return point{int(s[0]), int(s[1])} }
func (r *room) step(w *worker) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.node.Load() != w {
		return
	}
	r.tick++
	for _, p := range r.pilots {
		if !p.peer.attached {
			continue
		}
		p.X, p.Y = game.Step(p.X, p.Y, p.x, p.y)
		for i, s := range r.stars {
			if game.Hit(p.X, p.Y, s[0], s[1]) {
				p.Score++
				r.stars[i] = star(i + int(r.tick) + 11)
			}
		}
	}
	if len(r.pilots) == 0 {
		return
	}
	payload, _ := json.Marshal(snapshot{w.id, r.epoch, r.pilots, r.stars})
	frame := c.StateUpdate{Lane: "reliable-unordered", Kind: "StateUpdate", Generation: "1", Sequence: count(r.tick), Tick: count(r.tick), Data: c.StateUpdateData{PartCount: 1, Payload: c.Bytes(base64.StdEncoding.EncodeToString(payload))}}
	for _, p := range r.pilots {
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
func (w *worker) run() {
	ticker := time.NewTicker(time.Second / 30)
	defer ticker.Stop()
	for {
		select {
		case <-w.service.Context().Done():
			return
		case <-ticker.C:
			w.rooms.Range(func(k, _ any) bool { k.(*room).step(w); return true })
		}
	}
}
