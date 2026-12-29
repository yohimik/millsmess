package ports

import (
	"context"

	c "github.com/yohimik/millsmess/pkg/contracts"
)

// Publisher orders queued work by session key.
type Publisher interface {
	Publish(ctx context.Context, topic, key string, payload []byte) error
}

// Subscriber consumes one configured Engine inbox.
// A nil handler result completes a delivery. An error requests redelivery.
// Consume must stop on cancellation or return a terminal transport error.
type Subscriber interface {
	Consume(ctx context.Context, handle func(context.Context, []byte) error) error
}

// Queue is the driver lifecycle used at startup and shutdown.
type Queue interface {
	Publisher
	Subscriber
	Ping(context.Context) error
	Close()
}

// Confirmations waits for placement before Inspector admits members.
type Confirmations interface {
	WaitPlaced(ctx context.Context, message c.MessageID) error
}
