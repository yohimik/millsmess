package inspector

import (
	"context"
	"crypto/rand"
	"errors"
	"slices"
	"strconv"
	"sync"
	"time"

	c "github.com/yohimik/millsmess/pkg/contracts"
	"github.com/yohimik/millsmess/pkg/ports"
	"github.com/yohimik/millsmess/pkg/session"
)

func newMessageID() c.MessageID { return c.MessageID(rand.Text()) }

func count(v int64) c.Counter { return c.Counter(strconv.FormatInt(v, 10)) }

func stamp(t time.Time) c.Timestamp { return c.Timestamp(t.UTC().Format("2006-01-02T15:04:05.000Z")) }

func now() c.Timestamp { return stamp(time.Now()) }

// Commands is implemented by the regional inbox publisher and by local workers.
type Commands interface {
	PlaceSession(context.Context, *c.PlaceSession) error
	SyncRoomMember(context.Context, *c.SyncRoomMember) error
}

type Target struct {
	Capacity func(context.Context) (int, int, error)
	ID       c.EngineID
	Commands Commands
	Limit    func(context.Context) (int, error)
}

type target struct {
	Target
	sessions, load int
}

type runtime struct {
	EmptyHandlers
	profile  session.Profile
	region   c.RegionID
	ins      *Service
	hooks    []RegisterHooks
	workers  []*target
	budget   int
	reserve  bool
	fleet    *fleet
	video    bool
	mu       sync.Mutex
	rooms    map[c.RoomID]*room
	online   map[c.ConnectionID]*peer // connection ID
	byPlayer map[c.PlayerID][]*peer
	serial   int64
}

type Principal = ports.Principal

type peer struct {
	request sync.Mutex
	Principal
	connection c.ConnectionID
	generation c.Counter
	room       *room
	joined     bool
	output     map[string]any
}

type peerKey struct{}

func current(ctx context.Context) *peer { return ctx.Value(peerKey{}).(*peer) }

type room struct {
	paired, sealed bool
	reserved       c.PlayerID
	code           c.RoomID
	owner          c.PlayerID
	session        c.SessionID
	limit          int
	node           *target
	epoch          int64
	players        []*peer
	pendingUntil   time.Time
}

type fault string

func (f fault) Error() string { return string(f) }

const (
	denied   fault = "forbidden"
	invalid  fault = "message-invalid"
	capacity fault = "capacity-exhausted"
)

func (a *runtime) ReportPresence(ctx context.Context, msg *c.ReportPresence) error {
	p := current(ctx)
	a.mu.Lock()
	defer a.mu.Unlock()
	peers := a.byPlayer[p.Player]
	if msg.Data.State == "connected" {
		if a.online[p.connection] != nil || a.profile.MaxPlayers > 0 && len(a.online) >= len(a.workers)*a.budget {
			return capacity
		}
		a.serial++
		p.generation = count(a.serial)
		a.online[p.connection] = p
		a.byPlayer[p.Player] = append(peers, p)
	} else if a.online[p.connection] == p && msg.Data.Generation != nil && *msg.Data.Generation == p.generation {
		delete(a.online, p.connection)
		if len(peers) == 1 {
			delete(a.byPlayer, p.Player)
		} else {
			a.byPlayer[p.Player] = slices.DeleteFunc(peers, func(other *peer) bool { return other == p })
		}
		if a.fleet != nil {
			a.fleet.leave(ctx, p)
		}
		a.release(ctx, p)
	}
	return nil
}

// A room reservation and its seat belong to one of the player's connections.
func (a *runtime) binding(player c.PlayerID, r *room) *peer {
	for _, p := range a.byPlayer[player] {
		if p.room == r {
			return p
		}
	}
	return nil
}

func (a *runtime) release(ctx context.Context, p *peer) {
	r := p.room
	if r == nil {
		return
	}
	if r.reserved == p.Player {
		r.reserved = ""
	}
	if p.joined {
		r.players = slices.DeleteFunc(r.players, func(x *peer) bool { return x == p })
		if !a.reserve || r.limit == 0 {
			r.node.load--
		}
		if len(r.players) == 0 {
			r.pendingUntil = time.Now().Add(10 * time.Minute)
		}
	}
	if r.owner != p.Player {
		return
	}
	if len(r.players) > 0 {
		r.owner = r.players[0].Player
		return
	}
	delete(a.rooms, r.code)
	if r.node != nil {
		a.end(ctx, r, p)
	}
}

func (a *runtime) end(ctx context.Context, r *room, p *peer) {
	r.node.load--
	if a.reserve {
		r.node.load -= r.limit
	}
	r.node.sessions--
	reason := "left"
	msg := a.membership(p, r, r.epoch, c.CorrelationID(rand.Text()))
	msg.Data.Action, msg.Data.Reason = "leave", &reason
	// The final leave releases even an allocation whose owner never attached.
	// Unreachable workers also expire empty allocations independently.
	_ = r.node.Commands.SyncRoomMember(ctx, msg)
	r.node, r.session = nil, ""
}

// Recover a reservation when the room owner stays connected without joining.
// Engine independently expires an empty session if the leave cannot be delivered.
func (a *runtime) expireEmpty(ctx context.Context, r *room, now time.Time) bool {
	if r == nil || r.node == nil || len(r.players) > 0 || now.Before(r.pendingUntil) {
		return false
	}
	a.end(ctx, r, a.binding(r.owner, r))
	return true
}

func (a *runtime) CreateRoom(ctx context.Context, q *c.CreateRoom) error {
	p := current(ctx)
	a.mu.Lock()
	defer a.mu.Unlock()
	d := q.Data
	if p.room != nil || string(d.GameID) != a.profile.GameID || d.RegionID != a.region || !a.profile.AllowsLimit(d.Settings.MaxPlayers) {
		return invalid
	}
	if a.fleet != nil && !a.fleet.ready(ctx, p, time.Now()) {
		return errors.New("engine-starting")
	}
	// Pair creation and placement under the same lock so that simultaneous
	// seekers cannot both become hosts. Never refill a completed pair.
	pair := a.profile.MatchPairs && d.Settings.Visibility == "public" && d.Settings.MaxPlayers == 2
	if pair {
		for _, candidate := range a.rooms {
			if candidate.paired && candidate.owner != p.Player && !candidate.sealed && candidate.reserved == "" && candidate.node != nil && !a.expireEmpty(ctx, candidate, time.Now()) {
				candidate.reserved = p.Player
				p.room = candidate
				p.output = map[string]any{"roomId": candidate.code, "revision": "1"}
				return nil
			}
		}
	}
	code := a.roomID()
	for a.rooms[code] != nil {
		code = a.roomID()
	}
	r := &room{code: code, owner: p.Player, limit: int(d.Settings.MaxPlayers), paired: pair}
	if pair {
		if err := a.start(ctx, p, r, q.CorrelationID); err != nil {
			return err
		}
	}
	a.rooms[r.code] = r
	p.room = r
	p.output = map[string]any{"roomId": r.code, "revision": "1"}
	return nil
}

func (a *runtime) choose(ctx context.Context, cost int) *target {
	if target := a.available(ctx, cost); target != nil {
		return target
	}
	// Reclaim expired reservations only when needed.
	now := time.Now()
	released := false
	for _, r := range a.rooms {
		if a.expireEmpty(ctx, r, now) {
			released = true
		}
	}
	if released {
		return a.available(ctx, cost)
	}
	return nil
}

func (a *runtime) available(ctx context.Context, cost int) *target {
	var best *target
	bestPressure := 101
	for _, w := range a.workers {
		if a.profile.MaxPlayers > 0 && w.load+cost > a.budget {
			continue
		}
		var limit, pressure int
		var err error
		if w.Capacity != nil {
			call, cancel := context.WithTimeout(ctx, 350*time.Millisecond)
			limit, pressure, err = w.Capacity(call)
			cancel()
		} else {
			limit, err = w.Limit(ctx)
		}
		if err != nil || w.sessions >= limit || (pressure >= 95 && w.sessions > 0) {
			continue
		}
		if best == nil || pressure < bestPressure || pressure == bestPressure && w.load < best.load {
			best, bestPressure = w, pressure
		}
		// Prefer a cool manager and avoid probing stopped workers.
		if a.reserve && pressure < 60 && (w.sessions+1)*100 <= limit*60 {
			break
		}
	}
	return best
}

func (a *runtime) StartSession(ctx context.Context, q *c.StartSession) error {
	p := current(ctx)
	a.mu.Lock()
	defer a.mu.Unlock()
	r := p.room
	a.expireEmpty(ctx, r, time.Now())
	if r == nil || r.owner != p.Player || r.code != q.Data.RoomID || r.session != "" {
		return denied
	}
	return a.start(ctx, p, r, q.CorrelationID)
}

func (a *runtime) start(ctx context.Context, p *peer, r *room, correlation c.CorrelationID) error {
	cost := 2
	if a.reserve && r.limit > 0 {
		cost = r.limit + 1
	}
	w := a.choose(ctx, cost)
	if w == nil {
		return capacity
	}
	session := c.SessionID(rand.Text())
	msg := &c.PlaceSession{
		MessageID: newMessageID(), CorrelationID: correlation, Type: c.MessageTypePlaceSession, Version: c.ProtocolVersion, OccurredAt: now(), RegionID: a.region, ProducerID: "inspector", ProducerIncarnation: "1", Key: c.QueueKey(session), ExpiresAt: stamp(time.Now().Add(10 * time.Second)), OwnerEpoch: "1",
		Data: c.PlaceSessionData{RoomID: r.code, SessionID: session, EngineID: w.ID, Mode: "allocate", Profile: c.GameProfile{GameID: c.GameID(a.profile.GameID), GameBuild: c.GameBuildID(a.profile.GameBuild), SimulationEncoding: c.SimulationEncoding(a.profile.Encoding()), TickRate: int64(a.profile.TickRate), SendRate: int64(a.profile.TickRate), Migratable: true, MaxPlayers: int64(r.limit)}}}

	if err := w.Commands.PlaceSession(ctx, msg); err != nil {
		return capacity
	}
	w.sessions++
	w.load++
	if a.reserve {
		w.load += r.limit
	}
	r.node, r.session, r.epoch = w, session, 1
	r.pendingUntil = time.Now().Add(10 * time.Minute)
	p.output = map[string]any{"sessionId": session, "engineId": w.ID}
	return nil
}

func (a *runtime) membership(p *peer, r *room, epoch int64, correlation c.CorrelationID) *c.SyncRoomMember {
	mid := newMessageID()
	return &c.SyncRoomMember{
		MessageID: mid, CorrelationID: correlation, Type: c.MessageTypeSyncRoomMember, Version: c.ProtocolVersion, OccurredAt: now(), RegionID: a.region, ProducerID: "inspector", ProducerIncarnation: "1", Key: c.QueueKey(p.Player), ExpiresAt: stamp(time.Now().Add(10 * time.Second)), OwnerEpoch: count(epoch), SagaID: c.SagaID(mid), Fence: p.generation,
		Data: c.SyncRoomMemberData{SessionID: r.session, RoomID: r.code, PlayerID: p.Player, ConnectionID: p.connection, ControlGeneration: p.generation}}
}

func acceptsEncoding(offered *[]c.SimulationEncoding, encoding string) bool {
	if offered == nil {
		return encoding == "binary"
	}
	return slices.Contains(*offered, c.SimulationEncoding(encoding))
}

func (a *runtime) JoinRoom(ctx context.Context, q *c.JoinRoom) error {
	p := current(ctx)
	a.mu.Lock()
	defer a.mu.Unlock()
	r := a.rooms[q.Data.RoomID]
	a.expireEmpty(ctx, r, time.Now())
	if r == nil || r.session == "" {
		return errors.New("room-closed")
	}
	if p.joined || (p.room != nil && p.room != r) || q.Data.Role != "player" || !acceptsEncoding(q.Data.SimulationEncodings, a.profile.Encoding()) {
		return denied
	}
	if owner := a.binding(p.Player, r); owner != nil && owner != p {
		return denied
	}

	if (r.limit > 0 && len(r.players) >= r.limit) || r.sealed || r.paired && r.owner != p.Player && r.reserved != "" && r.reserved != p.Player {
		return errors.New("room-full")
	}
	if a.fleet != nil && !a.fleet.ready(ctx, p, time.Now()) {
		return errors.New("engine-starting")
	}
	w, epoch := r.node, r.epoch
	cost := 1 + len(r.players)
	if r.limit > 0 && !a.reserve && w.load+1 > a.budget {
		w = a.choose(ctx, cost+1)
		if w == nil {
			return capacity
		}
		epoch++
	}
	msg := a.membership(p, r, epoch, q.CorrelationID)
	msg.Data.Action, msg.Data.Role = "join", &q.Data.Role

	if err := w.Commands.SyncRoomMember(ctx, msg); err != nil {
		return capacity
	}
	// Commit reservations only after the target accepted the placement.
	if w != r.node {
		r.node.sessions--
		r.node.load -= cost
		w.sessions++
		w.load += cost
		r.node, r.epoch = w, epoch
	}
	p.room, p.joined = r, true
	r.players = append(r.players, p)
	r.sealed = r.paired && len(r.players) == 2
	if r.paired && p.Player != r.owner {
		r.reserved = p.Player
	}
	if !a.reserve || r.limit == 0 {
		w.load++
	}
	p.output = map[string]any{"ticket": rand.Text(), "sessionId": r.session, "schemaHash": a.profile.SchemaHash, "video": a.video, "roomId": r.code}
	if a.reserve {
		p.output["engineNode"] = string(w.ID)
	}
	return nil
}

func (g *runtime) presence(ctx context.Context, state string) error {
	p := current(ctx)
	data := c.ReportPresenceData{State: state, SocketID: "gateway", ConnectionID: p.connection, RoomIDs: []c.RoomID{}}
	if state == "closed" {
		data.Generation = &p.generation
	}
	return g.ins.ReportPresence.Publish(ctx, &c.ReportPresence{MessageID: newMessageID(), Type: c.MessageTypeReportPresence, Version: c.ProtocolVersion, OccurredAt: now(), CorrelationID: c.CorrelationID(rand.Text()), Data: data})
}

// Codes stay stable across directory reordering and default changes.
// An unsharded local developer build uses the first prefix.
func (a *runtime) roomID() c.RoomID {
	prefix := "00"
	if a.region == "eu" {
		prefix = "01"
	}
	return c.RoomID(prefix + rand.Text()[:8])
}
