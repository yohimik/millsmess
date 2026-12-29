package socket

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/yohimik/millsmess/pkg/bus"
	c "github.com/yohimik/millsmess/pkg/contracts"
	"github.com/yohimik/millsmess/pkg/ports"
)

func newMessageID() c.MessageID { return c.MessageID(rand.Text()) }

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
	connection c.ConnectionID
	generation c.Counter
	output     map[string]any
	link       Stream
	leave      func()
	revoked    <-chan []byte
}

type peerKey struct{}

func current(ctx context.Context) *peer { return ctx.Value(peerKey{}).(*peer) }

// The browser cannot supply the private connection ID or choose an upstream.
type proxy struct {
	EmptyHandlers
	inspector ports.Placement
	notary    ports.Notary
	dialer    ports.Dialer
	engine    string
	region    string
}

func (g *proxy) call(ctx context.Context, m any) error {
	p := current(ctx)
	body, _ := json.Marshal(m)
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	raw, err := g.inspector.Call(ctx, p.connection, body)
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
		p.generation = reply.Generation
	} else if reply.Result != nil {
		p.output = reply.Result
	}
	return nil
}

func (g *proxy) register(svc *Service) {
	svc.Connect.Use(func(ctx context.Context, m *c.Connect) (context.Context, error) {
		if err := g.verify(ctx, m); err != nil {
			return ctx, err
		}
		p := current(ctx)
		return svc.Admit(ctx, bus.Client{ConnectionID: p.connection, PlayerID: p.Player})
	})
}

func (g *proxy) verify(ctx context.Context, m *c.Connect) error {
	p := current(ctx)
	if p.Player != "" {
		return denied
	}
	verify := &c.VerifyToken{Type: c.MessageTypeVerifyToken, Version: c.ProtocolVersion, MessageID: newMessageID(), CorrelationID: m.CorrelationID, OccurredAt: now(), Data: c.VerifyTokenData{Token: m.Data.Token}}
	auth, stop := context.WithTimeout(ctx, 5*time.Second)
	defer stop()
	principal, err := g.notary.Verify(auth, verify)
	if err != nil || principal.Player == "" || !principal.Expiry.After(time.Now()) {
		return denied
	}
	p.Principal = principal
	expiry := c.Timestamp(p.Expiry.UTC().Format("2006-01-02T15:04:05.000Z"))
	report := &c.ReportPresence{Type: c.MessageTypeReportPresence, Version: c.ProtocolVersion, MessageID: newMessageID(), CorrelationID: m.CorrelationID, OccurredAt: now(), Data: c.ReportPresenceData{State: "connected", ConnectionID: p.connection, SocketID: "gateway", PlayerID: &p.Player, ExpiresAt: &expiry, RoomIDs: []c.RoomID{}}}
	if err := g.call(ctx, report); err != nil {
		return err
	}
	if p.generation == "" {
		return denied
	}
	return nil
}

func (g *proxy) Connect(ctx context.Context, m *c.Connect) error {
	p := current(ctx)
	raw, _ := json.Marshal(c.AdmitConnection{MessageID: newMessageID(), Type: c.MessageTypeAdmitConnection, Version: c.ProtocolVersion, OccurredAt: now(), CorrelationID: m.CorrelationID,
		Data: c.AdmitConnectionData{ConnectionID: p.connection, Generation: p.generation, Token: m.Data.Token}})
	var err error
	p.revoked, err = g.notary.Watch(ctx, raw)
	return err
}

func (g *proxy) Disconnect(ctx context.Context, _ *c.Disconnect) error {
	p := current(ctx)
	if p.leave != nil {
		p.leave()
	}
	if p.generation == "" {
		return nil
	}
	err := g.call(context.WithoutCancel(ctx), &c.ReportPresence{Type: c.MessageTypeReportPresence, MessageID: newMessageID(), Version: c.ProtocolVersion, OccurredAt: now(), CorrelationID: c.CorrelationID(rand.Text()), Data: c.ReportPresenceData{State: "closed", SocketID: "gateway", ConnectionID: p.connection, Generation: &p.generation, RoomIDs: []c.RoomID{}}})
	p.generation = ""
	return err
}

func (g *proxy) DeleteAccount(ctx context.Context, m *c.DeleteAccount) error {
	p := current(ctx)
	ctx, stop := context.WithTimeout(ctx, 5*time.Second)
	defer stop()
	if err := g.notary.Delete(ctx, ports.Binding{Player: p.Player, Connection: p.connection, Generation: p.generation}, m); err != nil {
		return denied
	}
	p.output = map[string]any{"deleted": true}
	return nil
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
	// Resolve only an Inspector-selected ID against the configured private list.
	nodes := strings.Split(g.engine, ",")
	addr := nodes[0]
	if node, ok := result["engineNode"]; ok {
		delete(result, "engineNode")
		addr = ""
		for i, url := range nodes {
			if node == g.region+"-"+strconv.Itoa(i+1) {
				addr = url
				break
			}
		}
		if addr == "" {
			return invalid
		}
	}
	link, err := g.dialer.Dial(ctx, addr+"/session", headers)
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
