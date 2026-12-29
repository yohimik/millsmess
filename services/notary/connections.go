package notary

import (
	"context"
	"encoding/json"
	"github.com/yohimik/millsmess/pkg/ports"
	"io"
	"net/http"
	"slices"
	"sync"
	"time"

	c "github.com/yohimik/millsmess/pkg/contracts"
)

type connectionRepository interface {
	forget(ports.Binding) error
	revoked(c.PlayerID) bool
	admit(context.Context, *c.AdmitConnection, Principal) (<-chan []byte, error)
}

// Notary serves this installation-wide admission order.
// A response stream is the revocation path back to the exact Socket replica.
type connectionLimit struct {
	mu        sync.Mutex
	max       int
	users     map[c.PlayerID][]*connection
	forgotten map[c.PlayerID]bool
}

type connection struct {
	member bool
	target c.ConnectionSupersededData
	live   context.Context
	close  context.CancelFunc
	events chan []byte
}

func (l *connectionLimit) admit(ctx context.Context, m *c.AdmitConnection, p Principal) (<-chan []byte, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.forgotten[p.Player] {
		return nil, denied
	}
	live, cancel := context.WithDeadline(ctx, p.Expiry)
	if err := live.Err(); err != nil {
		cancel()
		return nil, err
	}
	current := slices.DeleteFunc(l.users[p.Player], func(c *connection) bool { return c.live.Err() != nil })
	l.users[p.Player] = current
	for _, c := range current {
		if c.target.ConnectionID == m.Data.ConnectionID {
			cancel()
			return nil, denied
		}
	}
	next := &connection{member: p.Member,
		target: c.ConnectionSupersededData{ConnectionID: m.Data.ConnectionID, Generation: m.Data.Generation},
		live:   live, close: cancel, events: make(chan []byte, 1),
	}
	if len(current) == l.max {
		old := current[0]
		raw, _ := json.Marshal(c.ConnectionSuperseded{MessageID: newMessageID(), Type: c.MessageTypeConnectionSuperseded, Version: c.ProtocolVersion, OccurredAt: now(), CorrelationID: m.CorrelationID, Data: old.target})
		old.events <- raw
		old.close()
		current = slices.Delete(current, 0, 1)
	}
	l.users[p.Player] = append(current, next)
	context.AfterFunc(live, func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		close(next.events)
		// A delayed close can only release this exact registration.
		rest := slices.DeleteFunc(l.users[p.Player], func(c *connection) bool { return c == next })
		if len(rest) == 0 {
			delete(l.users, p.Player)
		} else {
			l.users[p.Player] = rest
		}
	})
	return next.events, nil
}

func (l *connectionLimit) revoked(id c.PlayerID) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.forgotten[id]
}

func (l *connectionLimit) forget(b ports.Binding) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	sessions := l.users[b.Player]
	for _, entry := range sessions {
		if entry.target.ConnectionID != b.Connection || entry.target.Generation != b.Generation || entry.member || entry.live.Err() != nil {
			continue
		}
		if l.forgotten[b.Player] {
			return nil
		}
		l.forgotten[b.Player] = true
		// Keep the initiating stream alive until Socket sends the correlated reply.
		for _, other := range sessions {
			if other != entry {
				other.close()
			}
		}
		time.AfterFunc(lifetime, func() { l.mu.Lock(); delete(l.forgotten, b.Player); l.mu.Unlock() })
		return nil
	}
	return denied
}

type admissionKey struct{}
type admission struct {
	live   context.Context
	events <-chan []byte
}

// AdmitConnection verifies the token independently. No caller-supplied player
// ID can choose the account whose oldest connection is evicted.
func (a *Authority) AdmitConnection(ctx context.Context, m *c.AdmitConnection) error {
	out, ok := ctx.Value(admissionKey{}).(*admission)
	if !ok {
		return denied
	}
	p, err := a.service.VerifyToken.Call(ctx, &c.VerifyToken{Data: c.VerifyTokenData{Token: m.Data.Token}})
	if err != nil {
		return denied
	}
	// Retain the stream lifetime only, without the decoded token in Kit's context.
	grant := *m
	grant.Data.Token = ""
	out.events, err = a.connections.admit(out.live, &grant, p)
	return err
}

func (b *Authority) Watch(ctx context.Context, raw []byte) (<-chan []byte, error) {
	out := &admission{live: ctx}
	err := b.service.Receive(context.WithValue(ctx, admissionKey{}, out), "Socket", "PlayerConnects", raw)
	return out.events, err
}

func (b *Authority) watch(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 65536))
	if err != nil {
		http.Error(w, "invalid request", 400)
		return
	}
	events, err := b.Watch(r.Context(), raw)
	if err != nil {
		http.Error(w, "denied", 403)
		return
	}
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Cache-Control", "no-store")
	// Cloud Run can buffer a headers-only flush until the first body byte.
	// Socket skips blank lines, so start the stream without sending an event.
	if _, err := w.Write([]byte{'\n'}); err != nil {
		return
	}
	if http.NewResponseController(w).Flush() != nil {
		return
	}
	select {
	case event := <-events:
		if event != nil {
			w.Write(append(event, '\n'))
		}
	case <-b.service.Context().Done():
	}
}
