// Package ports defines transport boundaries without driver or service dependencies.
package ports

import (
	"context"
	"io"
	"net"
	"net/http"
	"time"

	c "github.com/yohimik/millsmess/pkg/contracts"
)

// Stream zero is control. Non-zero stream IDs are allocated by the client.
type Stream interface {
	Read(context.Context) (uint16, []byte, error)
	Write(context.Context, uint16, []byte) error
	Close()
}

type Acceptor interface {
	Accept(context.Context, func(context.Context, Stream)) http.HandlerFunc
}

type Dialer interface {
	Dial(context.Context, string, http.Header) (Stream, error)
}

type FrameHandler func(remote net.Addr, stream byte, frame []byte) []byte
type Native interface {
	Run(context.Context, FrameHandler, ...string) error
}

type GuestHandler func(context.Context, string) (c.GuestAccess, error)
type GuestAPI interface {
	Handler(time.Duration, GuestHandler) http.HandlerFunc
}

type Placement interface {
	Call(ctx context.Context, connection string, message []byte) ([]byte, error)
}

// Admission holds a verified connection open until its context ends or the
// Notary closes the returned channel to revoke it.
type Admission interface {
	Watch(ctx context.Context, request []byte) (<-chan []byte, error)
}

// Media negotiates a publisher and returns an SDP answer.
type Media interface {
	// The optional callback receives unordered binary inputs from this publisher.
	Publish(context.Context, string, func([]byte)) (Publication, string, error)
}

// StateChannel is reliable and ordered. A nonzero revision identifies a
// snapshot request. A rejected write leaves the sender's baseline intact.
type StateChannel interface {
	StateRevision() uint64
	SendState([]byte) bool
}

type Candidate = c.ICECandidate

// MediaPeer accepts ICE only after the remote description has bound a stream.
type MediaPeer interface {
	io.Closer
	AddCandidate(Candidate) error
}

// Publication can add independent receive-only feeds to an existing stream.
type Publication interface {
	StateChannel
	MediaPeer
	Subscribe(context.Context, string) (MediaPeer, string, error)
}

// Binding identifies one verified connection. Socket supplies all fields.
type Binding struct {
	Player     c.ID
	Connection c.ID
	Generation c.Counter
}

// Notary authenticates a connection and owns its global admission stream.
type Notary interface {
	Delete(context.Context, Binding, *c.DeleteAccount) error
	Admission
	Verify(context.Context, *c.VerifyToken) (Principal, error)
}

// Principal contains only the verified data needed to bind a connection.
type Principal struct {
	Player c.ID
	Member bool
	Expiry time.Time
}

// PlacementResponse is the private Inspector reply consumed by Socket.
type PlacementResponse struct {
	Error      string
	Result     map[string]any
	Generation c.Counter
}
