package inspector

import (
	"context"
	"errors"
	"testing"

	c "github.com/staringfun/millsmess/pkg/contracts"
)

type failingPublisher struct{}

func (failingPublisher) Publish(ctx context.Context, topic, key string, raw []byte) error {
	return context.DeadlineExceeded
}

func TestFailedPlacementNeverWaitsForConfirmation(t *testing.T) {
	q := EngineCommands{Publisher: failingPublisher{}}
	if err := q.PlaceSession(t.Context(), &c.PlaceSession{}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
}
