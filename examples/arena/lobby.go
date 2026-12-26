package main

import (
	"context"
	"crypto/rand"
	"errors"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	c "github.com/staringfun/millsmess/pkg/contracts"
	"github.com/staringfun/millsmess/pkg/ports"
	"github.com/staringfun/millsmess/services/inspector"
	"github.com/staringfun/millsmess/services/socket"
)

const seats = 6
const budget = 12
const hash = "34adc980baff17247afb09a277f4d480"

func id() c.ID                      { return c.ID(rand.Text()) }
func count(v int64) c.Counter       { return c.Counter(strconv.FormatInt(v, 10)) }
func stamp(t time.Time) c.Timestamp { return c.Timestamp(t.UTC().Format("2006-01-02T15:04:05.000Z")) }
func now() c.Timestamp              { return stamp(time.Now()) }

type arena struct {
	region string
	*inspector.Guests
	ins      *inspector.Service
	sock     *socket.Service
	workers  []*worker
	video    bool
	media    ports.Media
	listener ports.Acceptor
	api      ports.GuestAPI
	commands *inspector.EngineCommands
	handoff  ports.Handoff
	// Admission takes mu before a room lock. Simulation only takes the room lock.
	mu     sync.Mutex
	rooms  map[string]*room
	online map[string]*peer
	serial int64
}
type peer struct {
	request sync.Mutex
	inspector.Principal
	connection c.ID
	generation c.Counter
	room       *room
	player     *pilot
	ticket     string
	deadline   time.Time
	attached   bool
	stream     uint16
	updates    chan []byte
	output     any
	media      conference
	link       socket.Stream
}
type peerKey struct{}

func current(ctx context.Context) *peer { return ctx.Value(peerKey{}).(*peer) }

type room struct {
	mu      sync.Mutex
	code    string
	owner   c.ID
	session c.ID
	limit   int
	node    atomic.Pointer[worker]
	epoch   int64
	tick    int64
	pilots  []*pilot
	stars   [10]point
}

var (
	denied   = errors.New("forbidden")
	invalid  = errors.New("message-invalid")
	capacity = errors.New("capacity-exhausted")
)

func (a *arena) ReportPresence(ctx context.Context, msg *c.ReportPresence) error {
	p := current(ctx)
	a.mu.Lock()
	defer a.mu.Unlock()
	key := string(p.Player)
	if msg.Data.State == "connected" {
		if a.online[key] != nil || len(a.online) >= len(a.workers)*budget {
			return capacity
		}
		a.serial++
		p.generation = count(a.serial)
		a.online[key] = p
	} else if a.online[key] == p && msg.Data.Generation != nil && *msg.Data.Generation == p.generation {
		delete(a.online, key)
		a.release(p)
	}
	return nil
}
func (a *arena) release(p *peer) {
	r := p.room
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	w := r.node.Load()
	if p.player != nil {
		r.pilots = slices.DeleteFunc(r.pilots, func(x *pilot) bool { return x == p.player })
		w.load--
	}
	if len(r.pilots) == 0 && p.Player == r.owner {
		delete(a.rooms, r.code)
		if w != nil {
			w.rooms.Delete(r)
			w.load--
		}
	} else if p.Player == r.owner {
		r.owner = r.pilots[0].ID
	}
}
func (a *arena) CreateRoom(ctx context.Context, q *c.CreateRoom) error {
	p := current(ctx)
	a.mu.Lock()
	defer a.mu.Unlock()
	d := q.Data
	if p.room != nil || d.GameID != "skiff" || string(d.RegionID) != a.region || d.Settings.MaxPlayers > seats {
		return invalid
	}
	r := &room{code: rand.Text()[:8], owner: p.Player, limit: int(d.Settings.MaxPlayers)}
	for i := range r.stars {
		r.stars[i] = star(i)
	}
	a.rooms[r.code] = r
	p.room = r
	p.output = map[string]any{"roomId": r.code, "revision": "1"}
	return nil
}
func (a *arena) choose(cost int) *worker {
	var best *worker
	for _, candidate := range a.workers {
		if candidate.load+cost <= budget && (best == nil || candidate.load < best.load) {
			best = candidate
		}
	}
	return best
}
func (a *arena) StartSession(ctx context.Context, q *c.StartSession) error {
	p := current(ctx)
	a.mu.Lock()
	defer a.mu.Unlock()
	r := p.room
	if r == nil || r.owner != p.Player || r.code != string(q.Data.RoomID) || r.session != "" {
		return denied
	}
	w := a.choose(2)
	if w == nil {
		return capacity
	}
	session := id()
	msg := &c.PlaceSession{
		MessageID: id(), CorrelationID: q.CorrelationID, Type: "PlaceSession", Version: c.ProtocolVersion, OccurredAt: now(), RegionID: c.ID(a.region), ProducerID: "inspector", ProducerIncarnation: "1", Key: session, ExpiresAt: stamp(time.Now().Add(10 * time.Second)), OwnerEpoch: "1",
		Data: c.PlaceSessionData{RoomID: q.Data.RoomID, SessionID: session, EngineID: c.ID(w.id), Mode: "allocate", Profile: c.GameProfile{GameID: "skiff", GameBuild: "v1", SimulationEncoding: "json", TickRate: 30, SendRate: 30, Migratable: true, MaxPlayers: int64(r.limit)}}}
	if a.commands != nil {
		if err := a.commands.PlaceSession(ctx, msg); err != nil {
			return capacity
		}
		reserveSession(w, r, session)
		p.output = map[string]any{"sessionId": session, "engineId": w.id}
		return nil
	}
	return w.service.PlaceSession.Publish(ctx, msg)
}
func (a *arena) PlacementReply(ctx context.Context, m *c.PlacementReply) error {
	p := current(ctx)
	p.output = map[string]any{"sessionId": m.Data.SessionID, "engineId": m.Data.EngineID}
	return nil
}
func (a *arena) JoinRoom(ctx context.Context, q *c.JoinRoom) error {
	p := current(ctx)
	a.mu.Lock()
	defer a.mu.Unlock()
	r := a.rooms[string(q.Data.RoomID)]
	if r == nil || r.session == "" {
		return errors.New("room-closed")
	}
	if p.player != nil || (p.room != nil && p.room != r) || q.Data.Role != "player" || q.Data.SimulationEncodings == nil || !slices.Contains(*q.Data.SimulationEncodings, "json") {
		return denied
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.pilots) >= r.limit {
		return errors.New("room-full")
	}
	w := r.node.Load()
	// Move the entire live session between local workers under the tick lock.
	// Keep the session ID, simulation state, players and gateway streams intact.
	if w.load+1 > budget {
		cost := 1 + len(r.pilots)
		target := a.choose(cost + 1)
		if target == nil {
			return capacity
		}
		w.rooms.Delete(r)
		w.load -= cost
		target.load += cost
		r.epoch++
		r.node.Store(target)
		target.rooms.Store(r, true)
		w = target
	}
	previous := p.room
	p.room = r
	mid := id()
	msg := &c.SyncRoomMember{
		MessageID: mid, CorrelationID: q.CorrelationID, Type: "SyncRoomMember", Version: c.ProtocolVersion, OccurredAt: now(), RegionID: c.ID(a.region), ProducerID: "inspector", ProducerIncarnation: "1", Key: p.Player, ExpiresAt: stamp(time.Now().Add(10 * time.Second)), OwnerEpoch: count(r.epoch), SagaID: mid, Fence: p.generation,
		Data: c.SyncRoomMemberData{SessionID: r.session, RoomID: c.ID(r.code), PlayerID: p.Player, ConnectionID: p.connection, ControlGeneration: p.generation, Action: "join", Role: &q.Data.Role}}
	var err error
	if a.commands != nil {
		if a.commands.SyncRoomMember(ctx, msg) != nil {
			err = capacity
		} else {
			reserveSeat(w, r, p)
		}
	} else {
		err = w.service.SyncRoomMember.Publish(ctx, msg)
	}
	if err != nil {
		p.room = previous
		return err
	}
	p.ticket = rand.Text()
	p.deadline = time.Now().Add(10 * time.Second)
	p.output = map[string]any{"ticket": p.ticket, "sessionId": r.session, "schemaHash": hash, "video": a.video, "roomId": r.code}
	return nil
}

type gateway struct {
	socket.EmptyHandlers
	*arena
}

func (g *gateway) Connect(ctx context.Context, m *c.Connect) error {
	p := current(ctx)
	if p.Player != "" {
		return denied
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	auth, err := g.ins.VerifyToken.Call(ctx, &c.VerifyToken{MessageID: id(), Type: "VerifyToken", Version: c.ProtocolVersion, OccurredAt: now(), CorrelationID: m.CorrelationID, Data: c.VerifyTokenData{Token: m.Data.Token}})
	if err != nil {
		return err
	}
	p.Principal = auth
	return g.presence(ctx, "connected")
}
func (g *gateway) presence(ctx context.Context, state string) error {
	p := current(ctx)
	data := c.ReportPresenceData{State: state, SocketID: "gateway", ConnectionID: p.connection, RoomIds: []c.ID{}}
	if state == "closed" {
		data.Generation = &p.generation
	}
	return g.ins.ReportPresence.Publish(ctx, &c.ReportPresence{MessageID: id(), Type: "ReportPresence", Version: c.ProtocolVersion, OccurredAt: now(), CorrelationID: id(), Data: data})
}
func (g *gateway) Disconnect(ctx context.Context, m *c.Disconnect) error {
	return g.presence(ctx, "closed")
}
func (g *gateway) CreateRoom(ctx context.Context, q *c.CreateRoom) error {
	return g.ins.CreateRoom.Publish(ctx, q)
}
func (g *gateway) StartSession(ctx context.Context, q *c.StartSession) error {
	return g.ins.StartSession.Publish(ctx, q)
}
func (g *gateway) JoinRoom(ctx context.Context, q *c.JoinRoom) error {
	return g.ins.JoinRoom.Publish(ctx, q)
}
func (g *gateway) WebRTCSignal(ctx context.Context, m *c.WebRTCSignal) error {
	return current(ctx).room.node.Load().service.WebRTCSignal.Publish(ctx, m)
}
