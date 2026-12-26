package engine

import (
	"context"
	"errors"
	"log"

	"github.com/staringfun/millsmess/pkg/bus"
	"github.com/staringfun/millsmess/pkg/ports"
	"github.com/staringfun/millsmess/pkg/sessionengine"
)

// ErrRejected marks a permanent domain rejection, such as a stale placement.
const ErrRejected = sessionengine.ErrRejected

// ConsumeInbox binds the trusted sender and channel independently of the payload.
// Malformed and expired messages cannot succeed on retry. Propagate storage
// failures to the subscriber so it can retain the offset or nack the delivery.
func (s *Service) ConsumeInbox(ctx context.Context, subscriber ports.Subscriber) error {
	return subscriber.Consume(ctx, func(ctx context.Context, raw []byte) error {
		err := s.Receive(ctx, "Inspector", "EngineInbox", raw)
		if errors.Is(err, bus.ErrPayload) || errors.Is(err, bus.ErrRoute) || errors.Is(err, ErrRejected) {
			log.Printf("discarding Engine inbox delivery: %v", err)
			return nil
		}
		return err
	})
}
