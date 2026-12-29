package engine

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"net"
	"sync"

	"github.com/yohimik/millsmess/pkg/adapters/native"
	"github.com/yohimik/millsmess/pkg/adapters/tcpserver"
	c "github.com/yohimik/millsmess/pkg/contracts"
	"github.com/yohimik/millsmess/pkg/ports"
	"golang.org/x/time/rate"
)

// The control stream owns the seat. A direct path never creates an admission.
type gamePaths struct {
	address string
	kcp     bool
	seats   sync.Map
}
type gamePath struct {
	ordered, unordered ports.GameSend
	compact            bool
	mode               c.SessionTransport
	send               ports.GameSend // guarded by room.mu
	rtc                ports.MediaPeer
	limit              *rate.Limiter
	cancel             func()
}
type binding struct {
	ctx     context.Context
	p       *peer
	records map[c.SessionTransport]*native.Records
	mu      sync.Mutex
	remotes map[c.SessionTransport]string
}

func (w *worker) listenGame(ctx context.Context, cfg Config) error {
	tcp, udp := cfg.TCP, cfg.UDP
	if tcp == nil {
		tcp = tcpserver.Native{}
	}
	if udp == nil {
		w.paths.kcp = true
		udp = native.UDP{Active: func(id [8]byte) bool {
			_, ok := w.paths.seats.Load(id)
			return ok
		}}
	}
	addr, err := tcp.ListenGame(ctx, cfg.NativeAddr, w.paths.receive("tcp"))
	if err != nil {
		return err
	}
	if _, err = udp.ListenGame(ctx, addr.String(), w.paths.receive("udp")); err != nil {
		return err
	}
	w.paths.address = cfg.NativePublic
	if w.paths.address == "" {
		w.paths.address = addr.String()
		if cfg.ICEIP != "" {
			_, port, _ := net.SplitHostPort(addr.String())
			w.paths.address = net.JoinHostPort(cfg.ICEIP, port)
		}
	}
	return nil
}

func (g *gamePaths) receive(mode c.SessionTransport) ports.GamePacket {
	return func(remote string, packet []byte, write ports.GameSend) {
		if len(packet) < 8 {
			return
		}
		seat, ok := g.seats.Load([8]byte(packet[:8]))
		if !ok {
			return
		}
		b := seat.(*binding)
		b.mu.Lock()
		defer b.mu.Unlock()
		records := b.records[mode]
		if b.ctx.Err() != nil || b.remotes[mode] != "" && b.remotes[mode] != remote {
			return
		}
		data := records.Open(packet)
		if len(data) == 0 {
			return
		}
		b.remotes[mode] = remote
		b.p.receiveGame(b.ctx, mode, data, func(data []byte) bool {
			return len(data) <= 1156 && write(records.Seal(data))
		})
	}
}

func (g *gamePaths) bind(ctx context.Context, p *peer, ack *c.AttachAckData) {
	p.path.limit = rate.NewLimiter(100, 30)
	if g.address == "" {
		return
	}
	var secret [32]byte
	rand.Read(secret[:])
	key := c.Bytes(base64.StdEncoding.EncodeToString(secret[:]))
	ack.TransportKey, ack.NativeAddress = &key, &g.address
	if g.kcp {
		ack.Options = native.KCPOptions
	}
	b := &binding{ctx: ctx, p: p, records: map[c.SessionTransport]*native.Records{}, remotes: map[c.SessionTransport]string{}}
	for _, network := range []c.SessionTransport{"tcp", "udp"} {
		b.records[network] = native.NewRecords(secret[:], string(network), false)
	}
	id := b.records["tcp"].ID
	g.seats.Store(id, b)
	p.path.cancel = func() { g.seats.Delete(id) }
}

func (p *peer) closeGame() {
	if p.path.cancel != nil {
		p.path.cancel()
	}
	if p.path.rtc != nil {
		p.path.rtc.Close()
	}
}

func (w *worker) PingSession(ctx context.Context, m *c.PingSession) error {
	current(ctx).output = map[string]any{"type": m.Type, "data": map[string]any{"requestId": m.MessageID}}
	return nil
}

// Probe all available paths. Only the selected path can submit input or
// subscribe to updates. Sequence and tick are unsigned big endian integers.
func (p *peer) receiveGame(ctx context.Context, mode c.SessionTransport, data []byte, send ports.GameSend) {
	if len(data) == 0 || len(data) > 1156 || !p.path.limit.Allow() {
		return
	}
	r := p.room
	r.mu.Lock()
	if ctx.Err() != nil || r.game == nil {
		r.mu.Unlock()
		return
	}
	if channels := r.game.Channels(); channels != nil {
		switch mode {
		case c.SessionTransportWebrtcOrdered:
			p.path.ordered = send
		case c.SessionTransportWebrtcUnordered:
			p.path.unordered = send
		default:
			r.mu.Unlock()
			return
		}
		channels.Packet(p.player.Seat, mode == c.SessionTransportWebrtcOrdered, data)
		r.mu.Unlock()
		return
	}
	probe := data[0] == 0 && len(data) == 5
	if mode == p.path.mode {
		if probe || data[0] == 255 && len(data) == 1 {
			p.path.send = send
			if !probe {
				p.lastView = nil
			}
		} else if p.path.compact && data[0] == 4 {
			seq, n := binary.Uvarint(data[1:])
			if n > 0 && seq > 0 && seq <= 1<<32-1 && len(data) > n+1 {
				p.submit(int64(seq), data[n+1:])
			}
		} else if !p.path.compact && data[0] == 1 && len(data) > 5 {
			p.submit(int64(binary.BigEndian.Uint32(data[1:])), data[5:])
		}
	}
	tick := p.lastSent
	r.mu.Unlock()
	if probe {
		send(binary.BigEndian.AppendUint32(data[:5:5], tick))
	}
}

func (p *peer) direct() bool { return p.path.mode != "" && p.path.mode != "websocket" }

func (p *peer) sendUpdate(ctx context.Context, conn ports.Stream, frame []byte) bool {
	if !p.direct() {
		return conn.Write(ctx, p.stream, frame) == nil
	}
	p.room.mu.Lock()
	send := p.path.send
	p.room.mu.Unlock()
	if !send(frame) {
		p.room.mu.Lock()
		p.lastView = nil
		p.room.mu.Unlock()
	}
	return true
}
