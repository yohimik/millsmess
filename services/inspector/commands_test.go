package inspector

import (
	"context"
	"errors"
	"testing"

	"github.com/yohimik/millsmess/pkg/bus"
	c "github.com/yohimik/millsmess/pkg/contracts"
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
	if q.send(t.Context(), &c.MigrationClaimed{}) != bus.ErrRoute {
		t.Fatal("wrong sender")
	}
	for _, msg := range []c.EngineInboxMessage{&c.Drain{}, &c.ClaimAssigned{}} {
		if err := q.send(t.Context(), msg); err != context.DeadlineExceeded {
			t.Fatal(err)
		}
	}
	if err := q.SyncRoomMember(t.Context(), &c.SyncRoomMember{}); err != context.DeadlineExceeded {
		t.Fatal(err)
	}
}
