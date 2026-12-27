package socket

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"

	"github.com/yohimik/kit/pkg/pubsub"
)

// Event holds one encoded tuple. The generated constructors restrict outgoing
// messages to Socket's client-facing control routes.
type Event struct {
	name         string
	wire, fields []byte
}

func newEvent(name string, data any) Event {
	fields, err := json.Marshal(data)
	if err != nil || len(fields)+len(name)+5 > 65536 {
		return Event{}
	}
	wire := make([]byte, 0, len(fields)+len(name)+5)
	wire = strconv.AppendQuote(append(wire, '['), name)
	wire = append(wire, ',')
	start := len(wire)
	wire = append(wire, fields...)
	wire = append(wire, ']')
	return Event{name, wire, wire[start : len(wire)-1]}
}

type triggerKey struct{}

// Every target owns an independent Kit pool. Registering a handler on a room
// observes one broadcast. Registering on a socket observes each delivery to it.
type triggers struct {
	mu         sync.Mutex
	listeners  []*listener
	pool       atomic.Pointer[pubsub.StaticPool]
	send       func(context.Context, Event) error
	onListener func(int)
}

type listener struct {
	name   string
	handle pubsub.HandlerFunc
}

// Only listener edits rebuild this target's snapshot. Membership changes never
// touch a pool, and callbacks can unsubscribe without locking a delivery.
func (t *triggers) rebuild() {
	var pool pubsub.StaticPool
	for _, l := range t.listeners {
		pool.Subscribe(l.name, l.handle)
	}
	t.pool.Store(&pool)
}

func (t *triggers) Trigger(ctx context.Context, e Event) error {
	if e.wire == nil {
		return invalid
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return t.send(ctx, e)
}

func (t *triggers) listen(name string, handler func(context.Context, Event) error) func() {
	h := pubsub.HandlerFunc(func(ctx context.Context) (context.Context, error) {
		return ctx, handler(ctx, ctx.Value(triggerKey{}).(Event))
	})
	l := &listener{name, h}
	t.mu.Lock()
	t.listeners = append(t.listeners, l)
	t.rebuild()
	if t.onListener != nil {
		t.onListener(1)
	}
	t.mu.Unlock()
	return sync.OnceFunc(func() {
		t.mu.Lock()
		defer t.mu.Unlock()
		i := slices.Index(t.listeners, l)
		t.listeners = slices.Delete(t.listeners, i, i+1)
		t.rebuild()
		if t.onListener != nil {
			t.onListener(-1)
		}
	})
}

func (t *triggers) notify(ctx context.Context, e Event) error {
	pool := t.pool.Load()
	if pool == nil {
		return nil
	}
	_, err := pool.Trigger(context.WithValue(ctx, triggerKey{}, e), e.name)
	return err
}
