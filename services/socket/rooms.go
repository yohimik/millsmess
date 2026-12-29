package socket

import (
	"context"
	"errors"
	"runtime"
	"sync"
	"weak"

	c "github.com/yohimik/millsmess/pkg/contracts"
)

// Socket addresses one verified connection for its lifetime.
type Socket struct {
	triggers
	id      c.ConnectionID
	userID  c.PlayerID
	live    context.Context
	stream  Stream
	service *Service
	mu      sync.Mutex
	joined  map[*Room]bool
}

func (s *Socket) ID() c.ConnectionID    { return s.id }
func (s *Socket) UserID() c.PlayerID    { return s.userID }
func (s *Socket) Done() <-chan struct{} { return s.live.Done() }

func (s *Socket) deliver(ctx context.Context, event Event) error {
	if err := s.live.Err(); err != nil {
		return err
	}
	write, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(s.live, cancel)
	defer stop()
	if err := s.notify(write, event); err != nil {
		return err
	}
	return s.stream.Write(write, 0, event.wire)
}

// The three namespaces never overlap, even for identical IDs.
type roomKey struct {
	connection c.ConnectionID
	user       c.PlayerID
	group      c.RoomID
}

// Live sockets and their delivery groups are process-local.
type roomRepository interface {
	resolve(*Service, roomKey) *Room
}

func newRepositories() repositories {
	return repositories{rooms: &roomDirectory{}}
}

type roomDirectory struct {
	mu        sync.Mutex
	entries   map[roomKey]weak.Pointer[Room]
	listeners map[*Room]int
}

// Room is a local delivery group. Always use a pointer returned by Service.
type Room struct {
	triggers
	service *Service
	key     roomKey
	queue   roomQueue
}

func (s *Service) ByID(id c.ConnectionID) *Room { return s.room(roomKey{connection: id}) }
func (s *Service) ByUserID(id c.PlayerID) *Room { return s.room(roomKey{user: id}) }
func (s *Service) Room(id c.RoomID) *Room       { return s.room(roomKey{group: id}) }

// Members and callers retain a room. Empty, unreferenced rooms can be
// collected without breaking handles kept across disconnects and reconnects.
func (s *Service) room(key roomKey) *Room {
	return s.rooms.resolve(s, key)
}

func (d *roomDirectory) resolve(s *Service, key roomKey) *Room {
	d.mu.Lock()
	defer d.mu.Unlock()
	if existing := d.entries[key].Value(); existing != nil {
		return existing
	}
	if d.entries == nil {
		d.entries = make(map[roomKey]weak.Pointer[Room])
	}
	r := &Room{service: s, key: key}
	r.queue.init()
	r.send = r.broadcast
	r.onListener = func(delta int) { d.trackListener(r, delta) }
	ref := weak.Make(r)
	d.entries[key] = ref
	owner := weak.Make(d)
	runtime.AddCleanup(r, func(old weak.Pointer[Room]) {
		d := owner.Value()
		if d == nil {
			return
		}
		d.mu.Lock()
		defer d.mu.Unlock()
		if d.entries[key] == old {
			delete(d.entries, key)
		}
	}, ref)
	return r
}

// A registered handler keeps an empty room addressable until it unsubscribes.
func (d *roomDirectory) trackListener(r *Room, delta int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.listeners == nil {
		d.listeners = make(map[*Room]int)
	}
	d.listeners[r] += delta
	if d.listeners[r] == 0 {
		delete(d.listeners, r)
	}
}

// Join and Leave return true only when the membership changed. A socket's
// lock protects its reverse index. The ring orders operations across sockets.
func (r *Room) Join(s *Socket) bool {
	if s == nil || s.service != r.service || r.key == (roomKey{}) ||
		r.key.connection != "" && r.key.connection != s.id ||
		r.key.user != "" && r.key.user != s.userID {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.live.Err() != nil || s.joined[r] {
		return false
	}
	r.queue.run(join, s)
	s.joined[r] = true
	return true
}

func (r *Room) Leave(s *Socket) bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.joined[r] {
		return false
	}
	r.queue.run(leave, s)
	delete(s.joined, r)
	return true
}

func (r *Room) broadcast(ctx context.Context, event Event) error {
	if r.key == (roomKey{}) {
		return invalid
	}
	if r.key.connection == "" && (event.name == c.MessageTypeAttachRedirect || event.name == c.MessageTypeCredentialExpiring) {
		return denied
	}
	if err := r.service.Context().Err(); err != nil {
		return err
	}
	// Neither user callbacks nor network I/O execute in the ring.
	view := r.queue.run(snapshot, nil)
	if err := r.notify(ctx, event); err != nil {
		return err
	}
	var result error
	for _, m := range view {
		if m.left.Load() || m.socket.live.Err() != nil {
			continue
		}
		if err := m.socket.Trigger(ctx, event); err != nil {
			result = errors.Join(result, err)
		}
	}
	return result
}

// bind runs only after regional presence and global admission have succeeded.
func (s *Service) bind(ctx context.Context, conn Stream, p *peer) (*Socket, func()) {
	live, cancel := context.WithDeadline(ctx, p.Expiry)
	socket := &Socket{id: p.connection, userID: p.Player, live: live, stream: conn, service: s, joined: make(map[*Room]bool)}
	socket.send = socket.deliver
	s.ByID(socket.id).Join(socket)
	s.ByUserID(socket.userID).Join(socket)
	return socket, sync.OnceFunc(func() {
		cancel()
		socket.mu.Lock()
		defer socket.mu.Unlock()
		for r := range socket.joined {
			r.queue.run(leave, socket)
		}
		clear(socket.joined)
	})
}
