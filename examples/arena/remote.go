package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sync"
	"time"

	c "github.com/staringfun/millsmess/pkg/contracts"

	"github.com/staringfun/millsmess/services/inspector"
	"github.com/staringfun/millsmess/services/socket"
)

type placement struct {
	*arena
	peers sync.Map
}
type response struct {
	Error      string
	Result     map[string]any
	Principal  inspector.Principal
	Generation c.Counter
}

func (b *placement) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var reply response
	defer func() { json.NewEncoder(w).Encode(reply) }()
	key := r.Header.Get("X-Mme-Connection")
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 65536))
	var h header
	if key == "" || err != nil || json.Unmarshal(raw, &h) != nil {
		reply.Error = invalid.Error()
		return
	}
	ctx := r.Context()
	if h.Type == "VerifyToken" {
		var m c.VerifyToken
		if json.Unmarshal(raw, &m) != nil {
			reply.Error = denied.Error()
			return
		}
		principal, err := b.ins.VerifyToken.Call(ctx, &m)
		if err != nil {
			reply.Error = denied.Error()
			return
		}
		p := &peer{Principal: principal, connection: c.ID(key)}
		ctx = context.WithValue(ctx, peerKey{}, p)
		if err := (&gateway{arena: b.arena}).presence(ctx, "connected"); err != nil {
			reply.Error = capacity.Error()
			return
		}
		b.peers.Store(key, p)
		reply.Principal = principal
		reply.Generation = p.generation
		return
	}
	v, ok := b.peers.Load(key)
	if !ok {
		reply.Error = denied.Error()
		return
	}
	p := v.(*peer)
	p.request.Lock()
	defer p.request.Unlock()
	ctx = context.WithValue(ctx, peerKey{}, p)
	switch h.Type {
	case "CreateRoom", "JoinRoom", "StartSession":
		if time.Now().After(p.Expiry) {
			reply.Error = denied.Error()
			return
		}
	case "ReportPresence":
		var m c.ReportPresence
		if json.Unmarshal(raw, &m) != nil || m.Data.State != "closed" || m.Data.Generation == nil || *m.Data.Generation != p.generation {
			reply.Error = denied.Error()
			return
		}

	default:
		reply.Error = invalid.Error()
		return
	}
	p.output = nil
	if err := b.ins.Receive(ctx, "Socket", "Placement", raw); err != nil {
		reply.Error = err.Error()
		return
	}
	if h.Type == "ReportPresence" {
		b.peers.Delete(key)
	}
	reply.Result, _ = p.output.(map[string]any)
}

// The browser cannot supply the private connection ID or choose an upstream.
type proxy struct {
	socket.EmptyHandlers
	inspector, engine string
}

func (g *proxy) call(ctx context.Context, m any) error {
	p := current(ctx)
	body, _ := json.Marshal(m)
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "POST", g.inspector+"/placement", bytes.NewReader(body))
	req.Header.Set("X-Mme-Connection", string(p.connection))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return capacity
	}
	defer resp.Body.Close()
	var reply response
	if json.NewDecoder(resp.Body).Decode(&reply) != nil {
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
func (g *proxy) CreateRoom(ctx context.Context, m *c.CreateRoom) error     { return g.call(ctx, m) }
func (g *proxy) StartSession(ctx context.Context, m *c.StartSession) error { return g.call(ctx, m) }
func (g *proxy) JoinRoom(ctx context.Context, m *c.JoinRoom) error {
	if err := g.call(ctx, m); err != nil {
		return err
	}
	p := current(ctx)
	result, _ := p.output.(map[string]any)
	ticket, _ := result["ticket"].(string)
	if ticket == "" {
		return invalid
	}
	headers := http.Header{}
	headers.Set("X-Mme-Connection", string(p.connection))
	headers.Set("X-Mme-Ticket", ticket)
	link, err := socket.Dial(ctx, g.engine+"/session", headers)
	if err != nil {
		return capacity
	}
	p.link = &link
	return nil
}

func relay(parent context.Context, client, engine socket.Stream, expiry time.Time) {
	ctx, cancel := context.WithDeadline(parent, expiry)
	defer cancel()
	pipe := func(to, from socket.Stream) {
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
