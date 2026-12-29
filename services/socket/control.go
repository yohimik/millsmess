package socket

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"time"

	c "github.com/yohimik/millsmess/pkg/contracts"
	"golang.org/x/time/rate"
)

type header struct {
	Type, Kind    string
	MessageID     c.MessageID
	CorrelationID c.CorrelationID
}

// LocalSession passes a trusted stream directly to the development Engine.
type LocalSession func(context.Context, Stream, string, string)
type gateway struct {
	service   *Service
	region    string
	local     LocalSession
	onConnect func(*Service, *Socket)
}

func (g *gateway) play(parent context.Context, conn publicStream) {
	p := &peer{connection: c.ConnectionID(rand.Text())}
	ctx, cancel := context.WithCancel(context.WithValue(parent, peerKey{}, p))
	defer cancel()
	defer func() {
		if p.link != nil {
			p.link.Close()
		}
		if p.generation != "" {
			g.service.Disconnect.Publish(context.WithoutCancel(ctx), &c.Disconnect{MessageID: newMessageID(), Type: c.MessageTypeDisconnect, Version: c.ProtocolVersion, OccurredAt: now(), CorrelationID: c.CorrelationID(rand.Text())})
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
			if p.revoked == nil {
				return
			}
			data = map[string]any{"error": map[string]string{"code": err.Error()}, "requestId": h.MessageID}
		} else if h.Type == c.MessageTypeConnect {
			socket, leave := g.service.bind(ctx, conn.Stream, p)
			p.leave = func() {
				leave()
				cancel()
			}
			defer p.leave()
			if err := socket.TriggerPlayerConnected(ctx, c.PlayerConnectedData{
				Region: c.RegionID(g.region),
				Player: c.ConnectedPlayer{PlayerID: p.Player, ConnectionID: p.connection},
			}); err != nil {
				return
			}
			go g.watch(ctx, p.revoked, eviction{p.connection, p.generation, func() {
				leave()
				cancel()
				conn.Close()
			}})
			if g.onConnect != nil {
				g.onConnect(g.service, socket)
			}
			continue
		} else if h.Type == c.MessageTypeDisconnect {
			return
		} else if p.output == nil {
			continue
		} else {
			key := map[string]string{c.MessageTypeDeleteAccount: "deletedAccount", c.MessageTypeCreateRoom: "createdRoom", c.MessageTypeJoinRoom: "joinedRoom", c.MessageTypeStartSession: "startedSession"}[h.Type]
			data = map[string]any{"requestId": h.MessageID, key: p.output}
		}
		reply := map[string]any{"type": h.Type, "messageId": newMessageID(), "occurredAt": now(), "version": c.ProtocolVersion, "correlationId": h.CorrelationID, "data": data}
		buf, _ := json.Marshal(reply)
		if conn.Write(ctx, 0, buf) != nil {
			return
		}
		if err == nil && h.Type == c.MessageTypeDeleteAccount {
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

type eviction struct {
	connection c.ConnectionID
	generation c.Counter
	close      func()
}
type evictionKey struct{}

func (g *gateway) watch(ctx context.Context, events <-chan []byte, target eviction) {
	ctx = context.WithValue(ctx, evictionKey{}, target)
	for {
		select {
		case raw := <-events:
			if ctx.Err() != nil {
				return
			}
			if len(raw) == 0 || g.service.Receive(ctx, "Notary", "PlayerDisconnects", raw) != nil {
				// Losing the authority also ends the grant, including during relay.
				target.close()
				return
			}
		case <-ctx.Done():
			return
		}
	}
}

func (*proxy) ConnectionSuperseded(ctx context.Context, m *c.ConnectionSuperseded) error {
	target, ok := ctx.Value(evictionKey{}).(eviction)
	if !ok || m.Data.ConnectionID != target.connection || m.Data.Generation != target.generation {
		return nil
	}
	target.close()
	return nil
}

func (g *gateway) dispatch(ctx context.Context, p *peer, h header, raw []byte) error {
	switch h.Type {
	case c.MessageTypeConnect:
	case c.MessageTypeDeleteAccount, c.MessageTypeDisconnect, c.MessageTypeCreateRoom, c.MessageTypeStartSession, c.MessageTypeJoinRoom:
		if p.generation == "" {
			return denied
		}
	default:
		return invalid
	}
	return g.service.Receive(ctx, "client", "Control", raw)
}
