package inspector

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"sync"
	"time"

	c "github.com/yohimik/millsmess/pkg/contracts"
	"github.com/yohimik/millsmess/pkg/ports"
)

type placement struct {
	*runtime
	peers sync.Map
}

func (b *placement) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 65536))
	if err != nil {
		http.Error(w, "invalid request", 400)
		return
	}
	reply := b.place(r.Context(), r.Header.Get("X-Mme-Connection"), raw)
	json.NewEncoder(w).Encode(reply)
}

func (b *placement) Call(ctx context.Context, key string, raw []byte) ([]byte, error) {
	return json.Marshal(b.place(ctx, key, raw))
}

func (b *placement) place(ctx context.Context, key string, raw []byte) (reply ports.PlacementResponse) {
	var h struct{ Type string }
	if key == "" || json.Unmarshal(raw, &h) != nil {
		reply.Error = invalid.Error()
		return
	}
	if h.Type == c.MessageTypeVerifyToken {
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
		if err := b.presence(ctx, "connected"); err != nil {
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
	if h.Type == c.MessageTypeReportPresence {
		b.peers.Delete(key)
	}
	reply.Result = p.output
	return
}
