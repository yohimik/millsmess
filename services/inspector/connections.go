package inspector

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"sync"

	c "github.com/yohimik/millsmess/pkg/contracts"
)

type connectionRepository interface {
	admit(context.Context, *c.AdmitConnection, Principal) (<-chan []byte, error)
}

// Only the default Inspector serves this installation-wide admission order.
// A response stream is the revocation path back to the exact Socket replica.
type connectionLimit struct {
	mu    sync.Mutex
	max   int
	users map[c.ID][]*connection
}

type connection struct {
	target c.ConnectionSupersededData
	live   context.Context
	close  context.CancelFunc
	events chan []byte
}

func (l *connectionLimit) admit(ctx context.Context, m *c.AdmitConnection, p Principal) (<-chan []byte, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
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
	next := &connection{
		target: c.ConnectionSupersededData{ConnectionID: m.Data.ConnectionID, Generation: m.Data.Generation},
		live:   live, close: cancel, events: make(chan []byte, 1),
	}
	if len(current) == l.max {
		old := current[0]
		raw, _ := json.Marshal(c.ConnectionSuperseded{MessageID: id(), Type: c.MessageTypeConnectionSuperseded, Version: c.ProtocolVersion, OccurredAt: now(), CorrelationID: m.CorrelationID, Data: old.target})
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

type admissionKey struct{}
type admission struct {
	live   context.Context
	events <-chan []byte
}

// AdmitConnection verifies the token independently. No caller-supplied player
// ID can choose the account whose oldest connection is evicted.
func (a *runtime) AdmitConnection(ctx context.Context, m *c.AdmitConnection) error {
	out, ok := ctx.Value(admissionKey{}).(*admission)
	if !ok {
		return denied
	}
	p, err := a.ins.VerifyToken.Call(ctx, &c.VerifyToken{Data: c.VerifyTokenData{Token: m.Data.Token}})
	if err != nil {
		return denied
	}
	// Retain the stream lifetime only, without the decoded token in Kit's context.
	grant := *m
	grant.Data.Token = ""
	out.events, err = a.connections.admit(out.live, &grant, p)
	return err
}

func (b *placement) Watch(ctx context.Context, raw []byte) (<-chan []byte, error) {
	out := &admission{live: ctx}
	err := b.ins.Receive(context.WithValue(ctx, admissionKey{}, out), "Socket", "PlayerConnects", raw)
	return out.events, err
}

func (b *placement) watch(w http.ResponseWriter, r *http.Request) {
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
	if http.NewResponseController(w).Flush() != nil {
		return
	}
	select {
	case event := <-events:
		if event != nil {
			w.Write(append(event, '\n'))
		}
	case <-b.ins.Context().Done():
	}
}
