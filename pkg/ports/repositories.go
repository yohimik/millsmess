package ports

import (
	"context"
	c "github.com/yohimik/millsmess/pkg/contracts"
)

// PlacementRepository commits the session index and confirmation together.
type PlacementRepository interface {
	Refuse(ctx context.Context, message string) error
	Place(ctx context.Context, session, room, message string) error
	Room(ctx context.Context, session string) (string, error)
}

// AdmissionRepository hands a verified membership to one private connection.
// Take consumes it atomically, scoped to its region.
type AdmissionRepository interface {
	Admit(ctx context.Context, region string, member *c.SyncRoomMember) error
	Take(ctx context.Context, region, connection string) (*c.SyncRoomMember, error)
}

// EngineRepositories is the wiring boundary. Workers receive only the individual
// repository interfaces they use and never own the connection pool.
type EngineRepositories interface {
	PlacementRepository
	AdmissionRepository
	Confirmations
	Ping(context.Context) error
}
