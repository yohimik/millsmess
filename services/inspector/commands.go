package inspector

import (
	"context"
	"encoding/json"
	"time"

	"github.com/yohimik/millsmess/pkg/bus"
	c "github.com/yohimik/millsmess/pkg/contracts"
	"github.com/yohimik/millsmess/pkg/ports"
)

// queuedCommands directs room operations through the same generated queue
// publishers as other producers. The broker adapter subscribes before Start.
type queuedCommands struct {
	*Messages
	transport *EngineCommands
}
type routeKey struct{}

func sendToNode(ctx context.Context, m c.EngineInboxMessage) error {
	node, ok := ctx.Value(routeKey{}).(*EngineCommands)
	if !ok {
		return bus.ErrRoute
	}
	return node.send(ctx, m)
}

func (q queuedCommands) PlaceSession(ctx context.Context, m *c.PlaceSession) error {
	return q.PublishEngineInbox(m, context.WithValue(ctx, routeKey{}, q.transport))
}

func (q queuedCommands) SyncRoomMember(ctx context.Context, m *c.SyncRoomMember) error {
	return q.PublishEngineInbox(m, context.WithValue(ctx, routeKey{}, q.transport))
}

// EngineCommands sends an Engine's work in session order. The transport key
// remains the session ID even when the catalog's logical key is a player ID.
type EngineCommands struct {
	Topic         string
	Publisher     ports.Publisher
	Confirmations ports.Confirmations
}

func (q EngineCommands) PlaceSession(ctx context.Context, m *c.PlaceSession) error {
	return q.send(ctx, m)
}

func (q EngineCommands) SyncRoomMember(ctx context.Context, m *c.SyncRoomMember) error {
	return q.send(ctx, m)
}

func (q *EngineCommands) send(ctx context.Context, message c.EngineInboxMessage) error {
	var key string
	switch m := message.(type) {
	case *c.PlaceSession:
		key = string(m.Data.SessionID)
	case *c.SyncRoomMember:
		key = string(m.Data.SessionID)
	case *c.ClaimAssigned:
		key = string(m.Data.SessionID)
	case *c.Drain:
		key = string(m.Data.EngineID)
	default:
		return bus.ErrRoute
	}
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	raw, err := json.Marshal(message)
	if err != nil {
		return err
	}
	if err = q.Publisher.Publish(ctx, q.Topic, key, raw); err != nil {
		return err
	}
	if m, ok := message.(*c.PlaceSession); ok {
		return q.Confirmations.WaitPlaced(ctx, m.MessageID)
	}
	return nil
}
