package inspector

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"time"

	"github.com/yohimik/millsmess/pkg/bus"
	c "github.com/yohimik/millsmess/pkg/contracts"
	"github.com/yohimik/millsmess/pkg/ports"
)

type placement struct {
	*runtime
}

func (b *placement) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 65536))
	if err != nil {
		http.Error(w, "invalid request", 400)
		return
	}
	reply := b.place(r.Context(), c.ConnectionID(r.Header.Get("X-Mme-Connection")), raw)
	json.NewEncoder(w).Encode(reply)
}

func (b *placement) Call(ctx context.Context, key c.ConnectionID, raw []byte) ([]byte, error) {
	return json.Marshal(b.place(ctx, key, raw))
}

func (b *placement) place(ctx context.Context, key c.ConnectionID, raw []byte) (reply ports.PlacementResponse) {
	var h struct{ Type string }
	if key == "" || json.Unmarshal(raw, &h) != nil {
		reply.Error = invalid.Error()
		return
	}
	if h.Type == c.MessageTypeReportPresence {
		var m c.ReportPresence
		if json.Unmarshal(raw, &m) != nil || m.Data.ConnectionID != key {
			reply.Error = denied.Error()
			return
		}
		if m.Data.State == "connected" {
			d := m.Data
			if d.PlayerID == nil || *d.PlayerID == "" || d.ExpiresAt == nil || d.Generation != nil {
				reply.Error = denied.Error()
				return
			}
			expiry, err := time.Parse(time.RFC3339Nano, string(*d.ExpiresAt))
			if err != nil || !expiry.After(time.Now()) {
				reply.Error = denied.Error()
				return
			}
			p := &peer{Principal: Principal{Player: *d.PlayerID, Expiry: expiry}, connection: d.ConnectionID}
			ctx, err = b.ins.Admit(ctx, bus.Client{ConnectionID: p.connection, PlayerID: p.Player})
			if err != nil {
				reply.Error = denied.Error()
				return
			}
			ctx = context.WithValue(ctx, peerKey{}, p)
			if err := b.ins.ReportPresence.Publish(ctx, &m); err != nil {
				reply.Error = err.Error()
				return
			}
			reply.Generation = p.generation
			return
		}
	}
	b.mu.Lock()
	p := b.online[key]
	b.mu.Unlock()
	if p == nil {
		reply.Error = denied.Error()
		return
	}
	p.request.Lock()
	defer p.request.Unlock()
	b.mu.Lock()
	active := b.online[p.connection] == p
	b.mu.Unlock()
	if !active {
		reply.Error = denied.Error()
		return
	}
	ctx = context.WithValue(ctx, peerKey{}, p)
	switch h.Type {
	case c.MessageTypeCreateRoom, c.MessageTypeJoinRoom, c.MessageTypeStartSession:
		if time.Now().After(p.Expiry) {
			reply.Error = denied.Error()
			return
		}
	case c.MessageTypeReportPresence:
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
	reply.Result = p.output
	return
}
