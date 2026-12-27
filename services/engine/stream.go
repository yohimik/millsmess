package engine

import (
	"context"
	"encoding/json"
	"time"

	c "github.com/yohimik/millsmess/pkg/contracts"
	"github.com/yohimik/millsmess/pkg/ports"
	"golang.org/x/time/rate"
)

type header struct {
	Type, Kind               string
	MessageID, CorrelationID c.ID
}

func (a *pool) Serve(parent context.Context, node *Service, conn ports.Stream, ticket string, m *c.SyncRoomMember) {
	deadline, err := time.Parse(time.RFC3339, string(m.ExpiresAt))
	if err != nil || time.Now().After(deadline) || ticket == "" {
		return
	}
	p := &peer{Player: m.Data.PlayerID, generation: m.Data.ControlGeneration, ticket: ticket, deadline: deadline, updates: make(chan []byte, 1)}
	a.mu.Lock()
	r := a.rooms[string(m.Data.RoomID)]
	if r == nil || a.draining {
		a.mu.Unlock()
		return
	}
	p.room = r
	r.mu.Lock()
	err = r.node.Load().seat(p, m)
	if err == nil && r.owner == "" {
		r.owner = p.Player
	}
	r.mu.Unlock()
	a.mu.Unlock()
	if err != nil {
		return
	}
	defer p.media.close()
	defer a.release(p)
	ctx, cancel := context.WithCancel(context.WithValue(parent, peerKey{}, p))
	defer cancel()
	simulation := rate.NewLimiter(60, 60)
	for {
		stream, raw, err := conn.Read(ctx)
		if err != nil || stream == 0 || !simulation.Allow() {
			return
		}
		var h header
		if json.Unmarshal(raw, &h) != nil {
			return
		}
		p.output = nil
		attached := p.attached
		if err := a.dispatch(ctx, node, p, h, stream, raw); err != nil {
			p.output = map[string]any{"type": h.Type, "messageId": id(), "occurredAt": now(), "version": c.ProtocolVersion, "correlationId": h.CorrelationID, "data": map[string]any{"error": map[string]string{"code": err.Error()}, "requestId": h.MessageID}}
		}
		if p.output == nil {
			continue
		}
		buf, _ := json.Marshal(p.output)
		if conn.Write(ctx, stream, buf) != nil {
			return
		}
		if !attached && p.attached && a.profile.Encoding() == "json" {
			go func() {
				for {
					select {
					case <-ctx.Done():
						return
					case frame := <-p.updates:
						if conn.Write(ctx, p.stream, frame) != nil {
							cancel()
							return
						}
					}
				}
			}()
		}
	}
}

func (a *pool) dispatch(ctx context.Context, node *Service, p *peer, h header, stream uint16, raw []byte) error {
	if !p.attached {
		if h.Type != c.MessageTypeAttach {
			return denied
		}
		p.stream = stream
		return node.Receive(ctx, "client", "Session", raw)
	}
	if stream == p.stream && h.Kind == c.MessageTypeInputFrame && a.profile.Encoding() == "json" {
		return node.Receive(ctx, "client", "Simulation", raw)
	}
	if stream != p.stream && a.media != nil && (h.Type == c.MessageTypeMediaDescription || h.Type == c.MessageTypeMediaCandidates || h.Type == c.MessageTypeStopMedia) {
		p.signalStream = stream
		return node.Receive(ctx, "Socket", "Session", raw)
	}
	return invalid
}
