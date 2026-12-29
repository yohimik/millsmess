package engine

import (
	"context"
	"crypto/rand"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	c "github.com/yohimik/millsmess/pkg/contracts"
	"github.com/yohimik/millsmess/pkg/ports"
	"github.com/yohimik/millsmess/pkg/session"
	"github.com/yohimik/millsmess/pkg/sessionengine"
)

func newMessageID() c.MessageID { return c.MessageID(rand.Text()) }

func count(v int64) c.Counter { return c.Counter(strconv.FormatInt(v, 10)) }

func stamp(t time.Time) c.Timestamp { return c.Timestamp(t.UTC().Format("2006-01-02T15:04:05.000Z")) }

func now() c.Timestamp { return stamp(time.Now()) }

// pool holds live games that can move between workers in one process.
// Operations acquire the pool lock before a room lock. Ticks only lock the room.
type pool struct {
	recorder   *recorder
	pressure   atomic.Int32
	scaling    *scaler
	paths      gamePaths
	module     sessionengine.Module
	profile    session.Profile
	media      ports.Media
	mu         sync.Mutex
	rooms      map[c.RoomID]*room
	draining   bool
	lastActive time.Time
}

type worker struct {
	EmptyHandlers
	open   func(context.Context) error
	region c.RegionID
	repositories
	*pool
	id          c.EngineID
	maxSessions int
	sessions    int // guarded by pool.mu
	rooms       sync.Map
}

func newPool(module sessionengine.Module, media ports.Media) *pool {
	return &pool{module: module, profile: module.Describe(), media: media, rooms: map[c.RoomID]*room{}}
}

func (a *pool) newWorker(id c.EngineID, maxSessions int) *worker {
	if maxSessions < 1 {
		panic("maxSessions must be positive")
	}
	return &worker{pool: a, id: id, maxSessions: maxSessions}
}

type fault string

func (f fault) Error() string { return string(f) }

const (
	ErrFull     fault = "capacity-exhausted"
	ErrRejected fault = "engine command rejected"
	denied      fault = "forbidden"
	invalid     fault = "message-invalid"
)

type peer struct {
	admission    *c.SyncRoomMember
	Player       c.PlayerID
	generation   c.Counter
	room         *room
	player       *participant
	ticket       string
	deadline     time.Time
	attached     bool
	lastInput    time.Time
	disconnect   func()
	verified     bool
	stream       uint16
	signalStream uint16
	updates      chan []byte
	lastView     []byte
	lastAck      uint32
	path         gamePath
	lastSent     uint32
	output       any
	media        conference
	outputState  *stateStream
}

type peerKey struct{}

func current(ctx context.Context) *peer { return ctx.Value(peerKey{}).(*peer) }

type room struct {
	capture      *capture
	pendingUntil time.Time
	closing      bool
	ticking      atomic.Bool
	mu           sync.Mutex
	code         c.RoomID
	owner        c.PlayerID
	session      c.SessionID
	limit        int
	node         atomic.Pointer[worker]
	epoch        int64
	players      []*participant
	game         *sessionengine.Runner
}

// Allocate checks retries first so duplicate deliveries never consume a second slot.
func (w *worker) Allocate(code c.RoomID, sessionID c.SessionID, limit int) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.draining {
		return ErrFull
	}
	w.lastActive = time.Now()
	if r := w.pool.rooms[code]; r != nil {
		if r.session != sessionID || r.limit != limit || r.node.Load() != w {
			return ErrRejected
		}
		return nil
	}
	if w.sessions >= w.maxSessions {
		return ErrFull
	}
	r := &room{code: code, limit: limit, session: sessionID, epoch: 1, game: w.module.NewRunner(), pendingUntil: time.Now().Add(10 * time.Minute)}
	w.pool.rooms[code] = r
	w.take(r)
	return nil
}

func (w *worker) take(r *room) {
	w.sessions++
	r.node.Store(w)
	w.rooms.Store(r, true)
}

func (w *worker) drop(r *room) {
	w.rooms.Delete(r)
	w.sessions--
}

// Move swaps ownership between ticks. A full destination leaves the source intact.
func (w *worker) Move(m *c.SyncRoomMember) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	r := w.pool.rooms[m.Data.RoomID]
	if r == nil || r.session != m.Data.SessionID {
		return ErrRejected
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	old := r.node.Load()
	if old == w && m.OwnerEpoch == count(r.epoch) {
		return nil
	}
	if old == w || m.OwnerEpoch != count(r.epoch+1) {
		return ErrRejected
	}
	if w.sessions >= w.maxSessions {
		return ErrFull
	}
	old.drop(r)
	r.epoch++
	r.record("move", "")
	w.take(r)
	return nil
}

// CloseSession records Inspector's final leave. A private stream may still be
// draining, so the last detach and the queue delivery can arrive in either order.
func (w *worker) CloseSession(m *c.SyncRoomMember) {
	w.mu.Lock()
	defer w.mu.Unlock()
	r := w.pool.rooms[m.Data.RoomID]
	if r == nil || r.node.Load() != w || r.session != m.Data.SessionID || count(r.epoch) != m.OwnerEpoch {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.closing = true
	if len(r.players) == 0 {
		w.remove(r)
	}
}

func (a *pool) release(p *peer) {
	a.mu.Lock()
	defer a.mu.Unlock()
	r := p.room
	r.mu.Lock()
	defer r.mu.Unlock()
	p.player.Camera = ""
	if p.attached {
		r.record("leave", p.Player)
		r.game.Leave(p.player.Seat)
	}
	r.players = slices.DeleteFunc(r.players, func(x *participant) bool { return x == p.player })
	if len(r.players) == 0 {
		if r.closing {
			a.remove(r)
		} else {
			r.owner = ""
			r.pendingUntil = time.Now().Add(10 * time.Minute)
		}
	} else if r.owner == p.Player {
		r.owner = r.players[0].ID
	}
}

func (a *pool) remove(r *room) {
	delete(a.rooms, r.code)
	r.finishRecording()
	r.game.End()
	r.game = nil
	r.node.Swap(nil).drop(r)
}
