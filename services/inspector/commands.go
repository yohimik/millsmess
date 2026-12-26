package inspector

import (
	"context"
	"encoding/json"
	"time"

	c "github.com/staringfun/millsmess/pkg/contracts"
	"github.com/staringfun/millsmess/pkg/ports"
)

// EngineCommands sends an Engine's work in session order. The transport key
// remains the session ID even when the catalog's logical key is a player ID.
type EngineCommands struct {
	Topic         string
	Publisher     ports.Publisher
	Confirmations ports.Confirmations
}

func (q EngineCommands) PlaceSession(ctx context.Context, m *c.PlaceSession) error {
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	raw, err := json.Marshal(m)
	if err != nil {
		return err
	}
	if err = q.Publisher.Publish(ctx, q.Topic, string(m.Data.SessionID), raw); err != nil {
		return err
	}
	return q.Confirmations.WaitPlaced(ctx, string(m.MessageID))
}

func (q EngineCommands) SyncRoomMember(ctx context.Context, m *c.SyncRoomMember) error {
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	raw, err := json.Marshal(m)
	if err != nil {
		return err
	}
	return q.Publisher.Publish(ctx, q.Topic, string(m.Data.SessionID), raw)
}
