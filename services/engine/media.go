package engine

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"io"

	"golang.org/x/time/rate"

	c "github.com/yohimik/millsmess/pkg/contracts"
	"github.com/yohimik/millsmess/pkg/ports"
)

// Each player may publish one camera/microphone pair. Other players negotiate
// receive-only peers for that pair, so publishing bandwidth stays constant.
type conference struct {
	publisher ports.Publication
	feeds     map[string]io.Closer
}

func (m *conference) close() {
	if m.publisher != nil {
		m.publisher.Close()
	}
	for _, pc := range m.feeds {
		pc.Close()
	}
	*m = conference{}
}

// The first four bytes are a monotonic big-endian sequence. Use the same
// per-seat ordering as simulation frames and fence off replaced publishers.
func (p *peer) receiver(ctx context.Context, camera string) func([]byte) {
	limit := rate.NewLimiter(90, 15)
	return func(raw []byte) {
		if len(raw) <= 4 || !limit.Allow() {
			return
		}
		seq := int64(binary.BigEndian.Uint32(raw))
		p.room.mu.Lock()
		defer p.room.mu.Unlock()
		if ctx.Err() == nil && p.player.Camera == camera && p.room.game != nil {
			p.room.game.Input(p.player.Seat, seq, raw[4:])
		}
	}
}

type offer struct {
	Source string `json:"source"`
	SDP    string `json:"sdp"`
}

func (w *worker) WebRTCSignal(ctx context.Context, msg *c.WebRTCSignal) error {
	p := current(ctx)
	d := msg.Data
	var q offer
	if d.Action != "description" || d.Description == nil || d.Ticket == nil || *d.Ticket != p.ticket || json.Unmarshal([]byte(*d.Description), &q) != nil {
		return denied
	}
	m := &p.media
	if q.Source == "off" {
		p.room.mu.Lock()
		p.player.Camera = ""
		if p.outputState != nil {
			p.outputState.stop()
			p.outputState = nil
		}
		old := *m
		*m = conference{}
		p.room.mu.Unlock()
		old.close()
		return nil
	}
	var desc string
	if q.Source == "" {
		camera := string(id())
		var receive func([]byte)
		if w.profile.Encoding() == "binary" {
			receive = p.receiver(ctx, camera)
		}
		pub, answer, err := w.media.Publish(ctx, q.SDP, receive)
		if err != nil {
			return invalid
		}
		desc = answer
		p.room.mu.Lock()
		old := m.publisher
		m.publisher = pub
		p.player.Camera = camera
		if receive != nil {
			if p.outputState != nil {
				p.outputState.stop()
			}
			p.outputState = newStateStream(ctx, pub)
		}
		p.room.mu.Unlock()
		if old != nil {
			old.Close()
		}
	} else {
		var source ports.Publication
		p.room.mu.Lock()
		for _, player := range p.room.players {
			if player != p.player && (player.Camera == q.Source || (q.Source == "opponent" && w.profile.MatchPairs && player.Camera != "")) {
				source = player.peer.media.publisher
			}
		}
		p.room.mu.Unlock()
		if source == nil {
			return invalid
		}
		pc, answer, err := source.Subscribe(ctx, q.SDP)
		if err != nil {
			return invalid
		}
		desc = answer
		if m.feeds == nil {
			m.feeds = make(map[string]io.Closer)
		}
		// A restarted camera gets a new ID. Keep at most one feed per live camera.
		active := make(map[string]bool)
		p.room.mu.Lock()
		for _, participant := range p.room.players {
			active[participant.Camera] = true
		}
		p.room.mu.Unlock()
		for key, old := range m.feeds {
			if key == q.Source || !active[key] {
				old.Close()
				delete(m.feeds, key)
			}
		}
		m.feeds[q.Source] = pc
	}

	p.output = c.WebRTCSignal{Type: "WebRTCSignal", MessageID: id(), CorrelationID: msg.CorrelationID, OccurredAt: now(), Version: c.ProtocolVersion, Data: c.WebRTCSignalData{Action: "description", Description: &desc}}
	return nil
}
