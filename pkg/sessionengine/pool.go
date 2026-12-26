package sessionengine

import (
	"context"
	"crypto/rand"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	c "github.com/staringfun/millsmess/pkg/contracts"
	"github.com/staringfun/millsmess/pkg/ports"
	"github.com/staringfun/millsmess/pkg/session"
)

func id() c.ID { return c.ID(rand.Text()) }

func count(v int64) c.Counter { return c.Counter(strconv.FormatInt(v, 10)) }

func stamp(t time.Time) c.Timestamp { return c.Timestamp(t.UTC().Format("2006-01-02T15:04:05.000Z")) }

func now() c.Timestamp { return stamp(time.Now()) }

// Pool holds live games that can move between workers in one process.
// Operations acquire the pool lock before a room lock. Ticks only lock the room.
type Pool struct {
	module  Module
	profile session.Profile
	media   ports.Media
	mu      sync.Mutex
	rooms   map[string]*room
}

type Worker struct {
	*Pool
	id          string
	maxSessions int
	sessions    int // guarded by Pool.mu
	rooms       sync.Map
}

func NewPool(module Module, media ports.Media) *Pool {
	return &Pool{module: module, profile: module.Describe(), media: media, rooms: map[string]*room{}}
}

func (a *Pool) NewWorker(id string, maxSessions int) *Worker {
	if maxSessions < 1 {
		panic("maxSessions must be positive")
	}
	return &Worker{Pool: a, id: id, maxSessions: maxSessions}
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
	Player     c.ID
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
}

type peerKey struct{}

func current(ctx context.Context) *peer { return ctx.Value(peerKey{}).(*peer) }

type room struct {
	pendingUntil time.Time
	closing      bool
	ticking      atomic.Bool
	mu           sync.Mutex
	code         string
	owner        c.ID
	session      c.ID
	limit        int
	node         atomic.Pointer[Worker]
	epoch        int64
	tick         int64
	players      []*participant
	game         session.Session
}

// Allocate checks retries first so duplicate deliveries never consume a second slot.
func (w *Worker) Allocate(code string, sessionID c.ID, limit int) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if r := w.Pool.rooms[code]; r != nil {
		if r.session != sessionID || r.limit != limit || r.node.Load() != w {
			return ErrRejected
		}
		return nil
	}
	if w.sessions >= w.maxSessions {
		return ErrFull
	}
	r := &room{code: code, limit: limit, session: sessionID, epoch: 1, game: w.module.New(), pendingUntil: time.Now().Add(10 * time.Minute)}
	w.Pool.rooms[code] = r
	w.take(r)
	return nil
}

func (w *Worker) take(r *room) {
	w.sessions++
	r.node.Store(w)
	w.rooms.Store(r, true)
}

func (w *Worker) drop(r *room) {
	w.rooms.Delete(r)
	w.sessions--
}

// Move swaps ownership between ticks. A full destination leaves the source intact.
func (w *Worker) Move(m *c.SyncRoomMember) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	r := w.Pool.rooms[string(m.Data.RoomID)]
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
	w.take(r)
	return nil
}

// CloseSession records Inspector's final leave. A private stream may still be
// draining, so the last detach and the queue delivery can arrive in either order.
func (w *Worker) CloseSession(m *c.SyncRoomMember) {
	w.mu.Lock()
	defer w.mu.Unlock()
	r := w.Pool.rooms[string(m.Data.RoomID)]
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

func (a *Pool) release(p *peer) {
	a.mu.Lock()
	defer a.mu.Unlock()
	r := p.room
	r.mu.Lock()
	defer r.mu.Unlock()
	if p.attached {
		r.game.OnLeave(p.player.Seat)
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

func (a *Pool) remove(r *room) {
	delete(a.rooms, r.code)
	r.game.End()
	r.game = nil
	r.node.Swap(nil).drop(r)
}
