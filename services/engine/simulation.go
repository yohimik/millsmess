package engine

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/yohimik/millsmess/pkg/bus"
	c "github.com/yohimik/millsmess/pkg/contracts"
	"github.com/yohimik/millsmess/pkg/ports"
	"github.com/yohimik/millsmess/pkg/session"
)

type participant struct {
	ID     c.PlayerID
	Seat   int
	Camera string
	peer   *peer
}

func (p *participant) member() session.Player {
	return session.Player{ID: string(p.ID), Seat: p.Seat, Camera: p.Camera}
}

func (w *worker) seat(p *peer, m *c.SyncRoomMember) error {
	r := p.room
	if r.closing || r.limit > 0 && len(r.players) >= r.limit || m.OwnerEpoch != count(r.epoch) || m.Fence != p.generation || m.Data.SessionID != r.session || m.Data.PlayerID != p.Player || r.node.Load() != w {
		return denied
	}
	reserveSeat(r, p)
	return nil
}

func reserveSeat(r *room, p *peer) {
	seat := 0
	for seat < len(r.players) && r.players[seat].Seat == seat {
		seat++
	}
	p.player = &participant{ID: p.Player, Seat: seat, peer: p}
	r.players = slices.Insert(r.players, seat, p.player)
}

func (w *worker) register(svc *Service) {
	svc.Attach.Use(func(ctx context.Context, m *c.Attach) (context.Context, error) {
		p := current(ctx)
		d := m.Data
		if p.attached || d.Protocol != 1 || !slices.Contains(d.Supported, int64(1)) || d.Ticket == nil || *d.Ticket != p.ticket || time.Now().After(p.deadline) || string(d.SchemaHash) != w.profile.SchemaHash || !slices.Contains(d.SimulationEncodings, c.SimulationEncoding(w.profile.Encoding())) {
			return ctx, denied
		}
		p.verified = true
		return svc.Admit(ctx, bus.Client{PlayerID: p.Player, ConnectionID: p.admission.Data.ConnectionID})
	})
	svc.BeforeSoftStop(func(ctx context.Context) (context.Context, error) {
		w.mu.Lock()
		w.draining = true
		w.mu.Unlock()
		return ctx, nil
	})
	var workers sync.WaitGroup
	svc.OnClose(workers.Wait)
	svc.OnStart(func(ctx context.Context) (context.Context, error) {
		if w.open != nil {
			if err := w.open(ctx); err != nil {
				return ctx, err
			}
		}
		workers.Go(func() { w.Run(ctx) })
		return ctx, nil
	})
}

func (w *worker) Attach(ctx context.Context, m *c.Attach) error {
	p := current(ctx)
	// Reserve a seat only after ticket validation and all admission middleware.
	w.mu.Lock()
	defer w.mu.Unlock()
	if !p.verified || p.attached {
		return denied
	}
	if w.profile.SessionTransport && m.Data.Transport == nil {
		return invalid
	}
	if mode := m.Data.Transport; mode != nil {
		if w.profile.Encoding() != "json" && !w.profile.SessionTransport {
			return invalid
		}
		switch *mode {
		case "tcp", "udp":
			if w.paths.address == "" {
				return invalid
			}
		case "webrtc-ordered", "webrtc-unordered":
			if _, ok := w.media.(ports.GameRTC); !ok {
				return invalid
			}
		case "websocket":
		default:
			return invalid
		}
		p.path.mode = *mode
		p.path.compact = w.profile.SessionTransport
	}
	r := w.pool.rooms[p.admission.Data.RoomID]
	if r == nil || w.draining {
		return denied
	}
	p.room = r
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.game.Channels() != nil && p.path.mode != c.SessionTransportWebrtcUnordered {
		return invalid
	}
	if err := r.node.Load().seat(p, p.admission); err != nil {
		return err
	}
	if r.owner == "" {
		r.owner = p.Player
	}
	p.admission = nil
	p.attached = true
	p.lastInput = time.Now()
	r.game.Join(p.player.member())
	w.startRecording(r)
	r.record("join", p.Player)
	var roster []c.SessionPlayer
	for _, pl := range r.players {
		// An open session supplies a paged roster over its own channel.
		if (r.limit == 0 || r.limit > 576) && pl != p.player {
			continue
		}
		seat := int64(pl.Seat)
		roster = append(roster, c.SessionPlayer{PlayerID: pl.ID, Seat: &seat, Role: "player", Host: pl.ID == r.owner, Generation: "1", JoinedAtTick: "0"})
	}
	ack := c.AttachAckData{RequestID: m.MessageID, Protocol: 1, OwnerEpoch: count(r.epoch), Generation: "1", ServerTick: count(r.game.Tick()), TickRate: int64(w.profile.TickRate), SendRate: int64(w.profile.TickRate), SimulationEncoding: c.SimulationEncoding(w.profile.Encoding()), SnapshotSchemaHash: c.Digest(w.profile.SchemaHash), SyncModel: "server-authoritative", Role: "predicted", Seed: "1", Roster: roster, Options: "AA==", ResumeToken: rand.Text()}
	transport := "websocket"
	if m.Data.Transport != nil {
		w.paths.bind(ctx, p, &ack)
		transport = string(p.path.mode)
		if transport == "webrtc-ordered" || transport == "webrtc-unordered" {
			transport = "webrtc-datachannel"
		}
	}
	if w.profile.Encoding() == "binary" && !w.profile.SessionTransport {
		transport = "webrtc-datachannel"
	}
	for _, lane := range []c.Lane{"reliable-ordered", "reliable-unordered", "unreliable-sequenced"} {
		ack.Lanes = append(ack.Lanes, c.LaneBinding{Lane: lane, Mtu: 1200, Transport: transport})
	}
	p.output = c.AttachAck{MessageID: newMessageID(), Type: c.MessageTypeAttachAck, Version: c.ProtocolVersion, OccurredAt: now(), CorrelationID: m.CorrelationID, Data: ack}
	return nil
}

func (w *worker) InputFrame(ctx context.Context, m *c.InputFrame) error {
	p := current(ctx)
	if !p.attached || m.Generation != "1" || len(m.Data.Entries) > 1 {
		return invalid
	}
	if len(m.Data.Entries) == 0 {
		if m.Data.Resync {
			p.room.mu.Lock()
			p.lastView = nil
			p.room.mu.Unlock()
		}
		return nil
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
	if m.Data.Resync {
		p.lastView = nil
	}
	p.submit(seq, payload)
	return nil
}

// All gameplay transports submit under the room lock. Retransmissions,
// old sequences, pings and baseline requests cannot extend a player's stay.
func (p *peer) submit(seq int64, payload []byte) {
	game, seat := p.room.game, p.player.Seat
	if seq > game.Sequence(seat) {
		game.Input(seat, seq, payload)
		p.lastInput = time.Now()
	}
}

// Cancel the stream and let Serve perform the normal leave exactly once.
// No transport I/O or roster edits occur under the simulation lock here.
func (r *room) expireInputs(now time.Time, timeout time.Duration) {
	for _, player := range r.players {
		p := player.peer
		if p.disconnect != nil && now.Sub(p.lastInput) >= timeout {
			p.disconnect()
			p.disconnect = nil
		}
	}
}

type recipients struct {
	members  []*participant
	channels session.Channels
	players  map[string]*peer
	teams    map[session.TeamID][]string
}

func (r *recipients) Player(id string, ordered bool, data []byte) bool {
	if r.players == nil {
		r.players = make(map[string]*peer, len(r.members))
		for _, p := range r.members {
			if p.peer.attached {
				r.players[string(p.ID)] = p.peer
			}
		}
	}
	p := r.players[id]
	if p == nil {
		return false
	}
	send := p.path.unordered
	if ordered {
		send = p.path.ordered
	}
	return send != nil && send(data)
}

func (r *recipients) Team(id session.TeamID, ordered bool, data []byte) int {
	if r.teams == nil {
		r.teams = make(map[session.TeamID][]string)
		for _, p := range r.members {
			if !p.peer.attached {
				continue
			}
			if team := r.channels.Team(p.Seat); team != "" {
				r.teams[team] = append(r.teams[team], string(p.ID))
			}
		}
	}
	count := 0
	for _, player := range r.teams[id] {
		if r.Player(player, ordered, data) {
			count++
		}
	}
	return count
}

func (r *room) step(w *worker) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.node.Load() != w || r.game == nil {
		return
	}
	if seconds := w.profile.InputIdleSeconds; seconds > 0 {
		r.expireInputs(time.Now(), time.Duration(seconds)*time.Second)
	}
	view := session.View{Node: string(w.id), Epoch: r.epoch}
	for _, p := range r.players {
		if !p.peer.attached {
			continue
		}
		view.Players = append(view.Players, p.member())
	}
	payload := r.game.Step(view)
	if channels := r.game.Channels(); channels != nil {
		channels.Flush(&recipients{members: r.players, channels: channels})
		return
	}
	if len(view.Players) == 0 {
		return
	}
	if w.profile.Encoding() == "binary" && !w.profile.SessionTransport {
		for _, p := range r.players {
			if p.peer.attached && p.peer.outputState != nil {
				p.peer.outputState.offer(payload)
			}
		}
		return
	}
	tick := uint32(r.game.Tick())
	for _, player := range r.players {
		p := player.peer
		ack := uint32(r.game.Sequence(player.Seat))
		compact := w.profile.SessionTransport
		if !p.attached || (p.direct() && p.path.send == nil) || (bytes.Equal(p.lastView, payload) && (!compact || ack == p.lastAck)) {
			continue
		}
		body := payload
		if compact {
			body = session.Delta(p.lastView, payload, tick-p.lastSent)
		}
		var raw []byte
		if p.direct() {
			if compact {
				raw = binary.AppendUvarint([]byte{3}, uint64(tick))
				raw = binary.AppendUvarint(raw, uint64(ack))
			} else {
				raw = binary.BigEndian.AppendUint32([]byte{2}, tick)
				raw = binary.BigEndian.AppendUint32(raw, ack)
			}
			raw = append(raw, body...)
		} else {
			t, a := count(r.game.Tick()), count(r.game.Sequence(player.Seat))
			frame := c.StateUpdate{Lane: "reliable-unordered", Kind: c.MessageTypeStateUpdate, Generation: "1", Sequence: t, Tick: t, Ack: c.StateAck{AckSequence: a, AckInputSequence: a}, Data: c.StateUpdateData{PartCount: 1, Payload: c.Bytes(base64.StdEncoding.EncodeToString(body))}}
			raw, _ = json.Marshal(frame)
		}
		select {
		case p.updates <- raw:
			p.lastView, p.lastSent, p.lastAck = payload, tick, ack
		default: // The next delta still references the last enqueued view.
		}
	}
}

// Placements that never receive an attachment expire with the handoff index.
func (w *worker) expire(now time.Time) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, r := range w.pool.rooms {
		if r.owner == "" && !now.Before(r.pendingUntil) {
			r.mu.Lock()
			w.remove(r)
			r.mu.Unlock()
		}
	}
}

// Run allows different rooms to tick in parallel. Each room has at most one
// in-flight tick, so a slow game cannot build a backlog or stall other games.
func (w *worker) Run(ctx context.Context) {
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
