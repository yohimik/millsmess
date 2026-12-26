package socket

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	c "github.com/staringfun/millsmess/pkg/contracts"
	"github.com/staringfun/millsmess/pkg/ports"
)

func id() c.ID { return c.ID(rand.Text()) }

func now() c.Timestamp { return c.Timestamp(time.Now().UTC().Format("2006-01-02T15:04:05.000Z")) }

type fault string

func (f fault) Error() string { return string(f) }

const (
	denied   fault = "forbidden"
	invalid  fault = "message-invalid"
	capacity fault = "capacity-exhausted"
)

type peer struct {
	ports.Principal
	connection c.ID
	generation c.Counter
	output     map[string]any
	link       Stream
}

type peerKey struct{}

func current(ctx context.Context) *peer { return ctx.Value(peerKey{}).(*peer) }

// The browser cannot supply the private connection ID or choose an upstream.
type proxy struct {
	EmptyHandlers
	inspector ports.Placement
	dialer    ports.Dialer
	engine    string
}

func (g *proxy) call(ctx context.Context, m any) error {
	p := current(ctx)
	body, _ := json.Marshal(m)
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	raw, err := g.inspector.Call(ctx, string(p.connection), body)
	if err != nil {
		return capacity
	}
	var reply ports.PlacementResponse
	if json.Unmarshal(raw, &reply) != nil {
		return invalid
	}
	if reply.Error != "" {
		return errors.New(reply.Error)
	}
	if reply.Generation != "" {
		p.Principal = reply.Principal
		p.generation = reply.Generation
	} else if reply.Result != nil {
		p.output = reply.Result
	}
	return nil
}

func (g *proxy) Connect(ctx context.Context, m *c.Connect) error {
	if current(ctx).Player != "" {
		return denied
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	return g.call(ctx, &c.VerifyToken{Type: "VerifyToken", Version: c.ProtocolVersion, MessageID: id(), CorrelationID: m.CorrelationID, OccurredAt: now(), Data: c.VerifyTokenData{Token: m.Data.Token}})
}

func (g *proxy) Disconnect(ctx context.Context, _ *c.Disconnect) error {
	p := current(ctx)
	if p.generation == "" {
		return nil
	}
	err := g.call(ctx, &c.ReportPresence{Type: "ReportPresence", MessageID: id(), Version: c.ProtocolVersion, OccurredAt: now(), CorrelationID: id(), Data: c.ReportPresenceData{State: "closed", SocketID: "gateway", ConnectionID: p.connection, Generation: &p.generation, RoomIds: []c.ID{}}})
	p.generation = ""
	return err
}

func (g *proxy) CreateRoom(ctx context.Context, m *c.CreateRoom) error { return g.call(ctx, m) }

func (g *proxy) StartSession(ctx context.Context, m *c.StartSession) error { return g.call(ctx, m) }

func (g *proxy) JoinRoom(ctx context.Context, m *c.JoinRoom) error {
	if err := g.call(ctx, m); err != nil {
		return err
	}
	p := current(ctx)
	result := p.output
	ticket, _ := result["ticket"].(string)
	if ticket == "" {
		return invalid
	}
	if g.dialer == nil {
		return nil
	}
	headers := http.Header{}
	headers.Set("X-Mme-Connection", string(p.connection))
	headers.Set("X-Mme-Ticket", ticket)
	link, err := g.dialer.Dial(ctx, g.engine+"/session", headers)
	if err != nil {
		return capacity
	}
	p.link = link
	return nil
}

func relay(parent context.Context, client, engine Stream, expiry time.Time) {
	ctx, cancel := context.WithDeadline(parent, expiry)
	defer cancel()
	pipe := func(to, from Stream) {
		defer cancel()
		for {
			stream, raw, err := from.Read(ctx)
			if err != nil || stream == 0 || to.Write(ctx, stream, raw) != nil {
				return
			}
		}
	}
	go pipe(client, engine)
	pipe(engine, client)
}
