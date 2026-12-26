package ports

import "context"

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
	WaitPlaced(ctx context.Context, message string) error
}

// Handoff holds expiring placement confirmations and one-use admission records.
type Handoff interface {
	Confirmations
	RegisterLimit(ctx context.Context, engine string, limit int) error
	SessionLimit(ctx context.Context, engine string) (int, error)
	Refuse(ctx context.Context, message string) error
	Place(ctx context.Context, session, room, message string) error
	Room(ctx context.Context, session string) (string, error)
	Admit(ctx context.Context, region, connection string, payload []byte) error
	Take(ctx context.Context, region, connection string) ([]byte, error)
	Ping(context.Context) error
	Close()
}
