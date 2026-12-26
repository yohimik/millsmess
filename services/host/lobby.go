package host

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
	"github.com/staringfun/millsmess/pkg/session"
	"github.com/staringfun/millsmess/services/engine"
	"github.com/staringfun/millsmess/services/inspector"
	"github.com/staringfun/millsmess/services/socket"
)

const budget = 12

func id() c.ID                      { return c.ID(rand.Text()) }
func count(v int64) c.Counter       { return c.Counter(strconv.FormatInt(v, 10)) }
func stamp(t time.Time) c.Timestamp { return c.Timestamp(t.UTC().Format("2006-01-02T15:04:05.000Z")) }
func now() c.Timestamp              { return stamp(time.Now()) }

type runtime struct {
	module  engine.Module
	profile session.Profile
	region  string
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
	player     *participant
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
	pendingUntil time.Time
	mu           sync.Mutex
	code         string
	owner        c.ID
	session      c.ID
	limit        int
	node         atomic.Pointer[worker]
	epoch        int64
	tick         int64
	players      []*participant
	game         session.Session
}

var (
	denied   = errors.New("forbidden")
	invalid  = errors.New("message-invalid")
	capacity = errors.New("capacity-exhausted")
)

func (a *runtime) ReportPresence(ctx context.Context, msg *c.ReportPresence) error {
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
func (a *runtime) release(p *peer) {
	r := p.room
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	w := r.node.Load()
	if p.player != nil {
		if p.attached && r.game != nil {
			r.game.OnLeave(p.player.Seat)
		}
		r.players = slices.DeleteFunc(r.players, func(x *participant) bool { return x == p.player })
		w.load--
	}
	if len(r.players) == 0 && p.Player == r.owner {
		a.remove(r)
	} else if p.Player == r.owner {
		r.owner = r.players[0].ID
	}
}

// The caller holds the admission lock and r.mu.
func (a *runtime) remove(r *room) {
	delete(a.rooms, r.code)
	if r.game != nil {
		r.game.End()
		r.game = nil
	}
	if w := r.node.Swap(nil); w != nil {
		w.rooms.Delete(r)
		w.load--
	}
}

func (a *runtime) CreateRoom(ctx context.Context, q *c.CreateRoom) error {
	p := current(ctx)
	a.mu.Lock()
	defer a.mu.Unlock()
	d := q.Data
	if p.room != nil || string(d.GameID) != a.profile.GameID || string(d.RegionID) != a.region || d.Settings.MaxPlayers < 1 || d.Settings.MaxPlayers > int64(a.profile.MaxPlayers) {
		return invalid
	}
	r := &room{code: rand.Text()[:8], owner: p.Player, limit: int(d.Settings.MaxPlayers)}
	a.rooms[r.code] = r
	p.room = r
	p.output = map[string]any{"roomId": r.code, "revision": "1"}
	return nil
}
func (a *runtime) choose(cost int) *worker {
	var best *worker
	for _, candidate := range a.workers {
		if candidate.load+cost <= budget && (best == nil || candidate.load < best.load) {
			best = candidate
		}
	}
	return best
}
func (a *runtime) StartSession(ctx context.Context, q *c.StartSession) error {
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
		Data: c.PlaceSessionData{RoomID: q.Data.RoomID, SessionID: session, EngineID: c.ID(w.id), Mode: "allocate", Profile: c.GameProfile{GameID: c.ID(a.profile.GameID), GameBuild: c.ID(a.profile.GameBuild), SimulationEncoding: "json", TickRate: int64(a.profile.TickRate), SendRate: int64(a.profile.TickRate), Migratable: true, MaxPlayers: int64(r.limit)}}}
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
func (a *runtime) PlacementReply(ctx context.Context, m *c.PlacementReply) error {
	p := current(ctx)
	p.output = map[string]any{"sessionId": m.Data.SessionID, "engineId": m.Data.EngineID}
	return nil
}
func (a *runtime) JoinRoom(ctx context.Context, q *c.JoinRoom) error {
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
	if len(r.players) >= r.limit {
		return errors.New("room-full")
	}
	w := r.node.Load()
	// Move the entire live session between local workers under the tick lock.
	// Keep the session ID, simulation state, players and gateway streams intact.
	if w.load+1 > budget {
		cost := 1 + len(r.players)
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
	p.output = map[string]any{"ticket": p.ticket, "sessionId": r.session, "schemaHash": a.profile.SchemaHash, "video": a.video, "roomId": r.code}
	return nil
}

type gateway struct {
	socket.EmptyHandlers
	*runtime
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
