package ports

import (
	"context"
	c "github.com/yohimik/millsmess/pkg/contracts"
)

// PlacementRepository commits the session index and confirmation together.
type PlacementRepository interface {
	Refuse(ctx context.Context, message c.MessageID) error
	Place(ctx context.Context, session c.SessionID, room c.RoomID, message c.MessageID) error
	Room(ctx context.Context, session c.SessionID) (c.RoomID, error)
}

// AdmissionRepository hands a verified membership to one private connection.
// Take consumes it atomically, scoped to its region.
type AdmissionRepository interface {
	Admit(ctx context.Context, region c.RegionID, member *c.SyncRoomMember) error
	Take(ctx context.Context, region c.RegionID, connection c.ConnectionID) (*c.SyncRoomMember, error)
}

// EngineRepositories is the wiring boundary. Workers receive only the individual
// repository interfaces they use and never own the connection pool.
type EngineRepositories interface {
	PlacementRepository
	AdmissionRepository
	Confirmations
	Ping(context.Context) error
}
