package socket

import (
	"context"
	"encoding/json"
	"time"

	c "github.com/yohimik/millsmess/pkg/contracts"
	"golang.org/x/time/rate"
)

type header struct {
	Type, Kind               string
	MessageID, CorrelationID c.ID
}

// LocalSession passes a trusted stream directly to the development Engine.
type LocalSession func(context.Context, Stream, string, string)
type gateway struct {
	service *Service
	local   LocalSession
}

func (g *gateway) play(parent context.Context, conn Stream) {
	p := &peer{connection: id()}
	ctx, cancel := context.WithCancel(context.WithValue(parent, peerKey{}, p))
	defer cancel()
	defer func() {
		if p.link != nil {
			p.link.Close()
		}
		if p.generation != "" {
			g.service.Disconnect.Publish(context.WithoutCancel(ctx), &c.Disconnect{MessageID: id(), Type: c.MessageTypeDisconnect, Version: c.ProtocolVersion, OccurredAt: now(), CorrelationID: id()})
		}
	}()
	control := rate.NewLimiter(20, 20)
	for {
		deadline := p.Expiry
		if p.Player == "" {
			deadline = time.Now().Add(5 * time.Second)
		}
		read, stop := context.WithDeadline(ctx, deadline)
		stream, raw, err := conn.Read(read)
		stop()
		if err != nil || stream != 0 || !control.Allow() {
			return
		}
		var h header
		if json.Unmarshal(raw, &h) != nil {
			return
		}
		p.output = nil
		err = g.dispatch(ctx, p, h, raw)
		var data any
		if err != nil {
			if p.generation == "" {
				return
			}
			data = map[string]any{"error": map[string]string{"code": err.Error()}, "requestId": h.MessageID}
		} else if h.Type == c.MessageTypeDisconnect {
			return
		} else if p.output == nil {
			continue
		} else {
			key := map[string]string{c.MessageTypeCreateRoom: "createdRoom", c.MessageTypeJoinRoom: "joinedRoom", c.MessageTypeStartSession: "startedSession"}[h.Type]
			data = map[string]any{"requestId": h.MessageID, key: p.output}
		}
		reply := map[string]any{"type": h.Type, "messageId": id(), "occurredAt": now(), "version": c.ProtocolVersion, "correlationId": h.CorrelationID, "data": data}
		buf, _ := json.Marshal(reply)
		if conn.Write(ctx, 0, buf) != nil {
			return
		}
		if err == nil && h.Type == c.MessageTypeJoinRoom {
			if g.local != nil {
				live, stop := context.WithDeadline(ctx, p.Expiry)
				defer stop()
				g.local(live, conn, string(p.connection), p.output["ticket"].(string))
			} else {
				relay(ctx, conn, p.link, p.Expiry)
			}
			return
		}
	}
}

func (g *gateway) dispatch(ctx context.Context, p *peer, h header, raw []byte) error {
	switch h.Type {
	case c.MessageTypeConnect:
	case c.MessageTypeDisconnect, c.MessageTypeCreateRoom, c.MessageTypeStartSession, c.MessageTypeJoinRoom:
		if p.generation == "" {
			return denied
		}
	default:
		return invalid
	}
	return g.service.Receive(ctx, "client", "Control", raw)
}
