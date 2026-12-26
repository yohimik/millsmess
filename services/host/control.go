package host

import (
	"context"
	"encoding/json"
	"time"

	"golang.org/x/time/rate"

	c "github.com/staringfun/millsmess/pkg/contracts"
	"github.com/staringfun/millsmess/services/socket"
)

type header struct {
	Type, Kind               string
	MessageID, CorrelationID c.ID
}

func (a *runtime) play(parent context.Context, conn socket.Stream) {
	p := &peer{connection: id(), updates: make(chan []byte, 1)}
	a.servePeer(parent, conn, p)
}
func (a *runtime) servePeer(parent context.Context, conn socket.Stream, p *peer) {
	ctx, cancel := context.WithCancel(context.WithValue(parent, peerKey{}, p))
	defer cancel()
	defer func() {
		if a.sock == nil {
			a.mu.Lock()
			a.release(p)
			a.mu.Unlock()
		} else if p.generation != "" {
			a.sock.Disconnect.Publish(context.WithoutCancel(ctx), &c.Disconnect{MessageID: id(), Type: "Disconnect", Version: c.ProtocolVersion, OccurredAt: now(), CorrelationID: id()})
		}
		p.media.close()
	}()
	control := rate.NewLimiter(20, 20)
	simulation := rate.NewLimiter(60, 60)
	for {
		deadline := p.Expiry
		if p.Player == "" {
			deadline = time.Now().Add(5 * time.Second)
		}
		read, stop := context.WithDeadline(ctx, deadline)
		stream, raw, err := conn.Read(read)
		stop()
		if err != nil || (stream == 0 && !control.Allow()) || (stream != 0 && !simulation.Allow()) {
			return
		}
		var h header
		if json.Unmarshal(raw, &h) != nil {
			return
		}
		p.output = nil
		attached := p.attached
		if err = a.dispatch(ctx, p, h, stream, raw); err != nil {
			if p.Player == "" || p.generation == "" {
				return
			}
			p.output = map[string]any{"error": map[string]string{"code": err.Error()}, "requestId": h.MessageID}
		} else if h.Type == "Disconnect" {
			return
		}
		if p.output == nil {
			continue
		}
		reply := p.output
		if err != nil || stream == 0 {
			data := p.output
			if err == nil {
				data = map[string]any{"requestId": h.MessageID, "result": p.output}
			}
			reply = map[string]any{"type": h.Type, "messageId": id(), "occurredAt": now(), "version": c.ProtocolVersion, "correlationId": h.CorrelationID, "data": data}
		}
		buf, _ := json.Marshal(reply)
		if conn.Write(ctx, stream, buf) != nil {
			return
		}
		if p.link != nil {
			defer p.link.Close()
			relay(ctx, conn, p.link, p.Expiry)
			return
		}
		if !attached && p.attached {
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
func (a *runtime) dispatch(ctx context.Context, p *peer, h header, stream uint16, raw []byte) error {
	if stream == 0 {
		if a.sock == nil {
			return denied
		}
		switch h.Type {
		case "Connect":
		case "Disconnect", "CreateRoom", "StartSession", "JoinRoom":
			if p.generation == "" {
				return denied
			}
		default:
			return invalid
		}
		return a.sock.Receive(ctx, "client", "Control", raw)
	}
	if p.player == nil {
		return denied
	}
	node := p.room.node.Load().service
	if !p.attached {
		if h.Type != "Attach" {
			return denied
		}
		p.stream = stream
		return node.Receive(ctx, "client", "Session", raw)
	}
	if stream == p.stream && h.Kind == "InputFrame" {
		return node.Receive(ctx, "client", "Simulation", raw)
	}
	if stream != p.stream && h.Type == "WebRTCSignal" && a.video {
		return a.sock.Receive(ctx, "client", "Session", raw)
	}
	return invalid
}
