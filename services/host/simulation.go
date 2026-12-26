package host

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
	"github.com/staringfun/millsmess/services/engine"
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

type worker struct {
	engine.EmptyHandlers
	*runtime
	id      string
	service *engine.Service
	load    int // room overhead plus occupied seats, guarded by runtime.mu
	rooms   sync.Map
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
	r.game = w.module.New()
	reserveSession(w, r, m.Data.SessionID)
	return w.ins.PlacementReply.Publish(ctx, &c.PlacementReply{
		MessageID: id(), CorrelationID: m.CorrelationID, Type: "PlacementReply", Version: c.ProtocolVersion, OccurredAt: now(), RegionID: "local", ProducerID: c.ID(w.id), ProducerIncarnation: "1", Key: m.Key, ExpiresAt: m.ExpiresAt, OwnerEpoch: m.OwnerEpoch,
		Data: c.PlacementReplyData{RequestID: m.MessageID, SessionID: r.session, EngineID: c.ID(w.id), Accepted: true}})
}
func (w *worker) SyncRoomMember(ctx context.Context, m *c.SyncRoomMember) error {
	p := current(ctx)
	r := p.room
	if len(r.players) >= r.limit || m.OwnerEpoch != count(r.epoch) || m.Fence != p.generation || m.Data.SessionID != r.session || m.Data.PlayerID != p.Player || r.node.Load() != w {
		return denied
	}
	reserveSeat(w, r, p)
	return nil
}
func reserveSeat(w *worker, r *room, p *peer) {
	seat := 0
	for slices.ContainsFunc(r.players, func(x *participant) bool { return x.Seat == seat }) {
		seat++
	}
	p.player = &participant{ID: p.Player, Seat: seat, peer: p}
	r.players = slices.Insert(r.players, seat, p.player)
	w.load++
}
func (w *worker) Attach(ctx context.Context, m *c.Attach) error {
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

func (w *worker) InputFrame(ctx context.Context, m *c.InputFrame) error {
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
func (r *room) step(w *worker) {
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
func (w *worker) expire(now time.Time) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, r := range w.runtime.rooms {
		if r.owner == "" && !now.Before(r.pendingUntil) {
			r.mu.Lock()
			w.remove(r)
			r.mu.Unlock()
		}
	}
}

func (w *worker) run() {
	ticker := time.NewTicker(time.Second / time.Duration(w.profile.TickRate))
	defer ticker.Stop()
	sweep := time.NewTicker(time.Minute)
	defer sweep.Stop()
	for {
		select {
		case <-w.service.Context().Done():
			return
		case now := <-sweep.C:
			if w.handoff != nil {
				w.expire(now)
			}
		case <-ticker.C:
			w.rooms.Range(func(k, _ any) bool { k.(*room).step(w); return true })
		}
	}
}
