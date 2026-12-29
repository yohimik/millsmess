package engine

import (
	"context"
	"crypto/rand"
	"encoding/binary"

	"github.com/pion/rtp"
	"github.com/yohimik/millsmess/pkg/adapters/pion"
	"golang.org/x/time/rate"

	c "github.com/yohimik/millsmess/pkg/contracts"
	"github.com/yohimik/millsmess/pkg/ports"
)

// Each player may publish one camera/microphone pair. Other players negotiate
// receive-only peers for that pair, so publishing bandwidth stays constant.
type conference struct {
	publisher     ports.Publication
	publishStream uint16
	feeds         map[string]feed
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

type feed struct {
	ports.MediaPeer
	stream uint16
}

func (w *worker) StopMedia(ctx context.Context, msg *c.StopMedia) error {
	p := current(ctx)
	if msg.Data.Ticket != p.ticket {
		return denied
	}
	m := &p.media
	for key, existing := range m.feeds {
		if existing.stream == p.signalStream {
			delete(m.feeds, key)
			existing.Close()
			return nil
		}
	}
	p.room.mu.Lock()
	if p.room.game != nil && p.room.game.Channels() != nil && p.signalStream != m.publishStream {
		p.room.mu.Unlock()
		return nil
	}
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

func (w *worker) MediaCandidates(ctx context.Context, msg *c.MediaCandidates) error {
	p := current(ctx)
	m := &p.media
	var target ports.MediaPeer
	if p.signalStream == 65535 {
		target = p.path.rtc
	}
	if m.publishStream == p.signalStream {
		target = m.publisher
	}
	for _, f := range m.feeds {
		if f.stream == p.signalStream {
			target = f
		}
	}
	if target == nil {
		return denied
	}
	for _, candidate := range msg.Data.Candidates {
		if target.AddCandidate(candidate) != nil {
			return invalid
		}
	}
	return nil
}

func (w *worker) MediaDescription(ctx context.Context, msg *c.MediaDescription) error {
	p := current(ctx)
	d := msg.Data
	if d.Ticket == nil || *d.Ticket != p.ticket || d.Description.Type != "offer" {
		return denied
	}
	m := &p.media
	key := ""
	if d.Description.Source != nil {
		key = string(*d.Description.Source)
	}
	if key != "" && m.publisher != nil && m.publishStream == p.signalStream {
		return denied
	}
	for source, f := range m.feeds {
		if source != key && f.stream == p.signalStream {
			return denied
		}
	}
	var desc string
	if p.signalStream == 65535 {
		game, ok := w.media.(ports.GameRTC)
		if !ok || key != "" || p.path.limit == nil || p.path.rtc != nil {
			return invalid
		}
		pc, answer, err := game.Game(ctx, d.Description.Sdp, func(mode c.SessionTransport, data []byte, send ports.GameSend) {
			p.receiveGame(ctx, mode, data, send)
		})
		if err != nil {
			return invalid
		}
		p.path.rtc = pc
		desc = answer
	} else if key == "" {
		camera := rand.Text()
		var receive func([]byte)
		if w.profile.Encoding() == "binary" && !w.profile.SessionTransport {
			receive = p.receiver(ctx, camera)
		}
		pub, answer, err := w.media.Publish(ctx, d.Description.Sdp, receive)
		if err != nil {
			return invalid
		}
		desc = answer
		p.room.mu.Lock()
		old := m.publisher
		m.publisher = pub
		m.publishStream = p.signalStream
		p.player.Camera = camera
		if p.room.capture != nil {
			if tapped, ok := pub.(interface{ Tap(pion.Tap) }); ok {
				tapped.Tap(func(video bool, pkt *rtp.Packet) { p.recordPacket(camera, video, pkt) })
			} else {
				p.room.capture.gaps.Add(1)
			}
		}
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
		var sender *participant
		p.room.mu.Lock()
		channels := p.room.game.Channels()
		for _, player := range p.room.players {
			if player != p.player && (player.Camera == key || (key == "opponent" && w.profile.MatchPairs && player.Camera != "")) {
				if channels != nil && !channels.AllowMedia(p.player.Seat, player.Seat, false) && !channels.AllowMedia(p.player.Seat, player.Seat, true) {
					break
				}
				sender = player
				source = player.peer.media.publisher
			}
		}
		p.room.mu.Unlock()
		if source == nil {
			return invalid
		}
		var pc ports.MediaPeer
		var answer string
		var err error
		if channels != nil {
			filtered, ok := source.(ports.FilteredPublication)
			if !ok {
				return denied
			}
			if old, ok := m.feeds[key]; ok {
				delete(m.feeds, key)
				old.Close()
			}
			pc, answer, err = filtered.SubscribeFiltered(ctx, d.Description.Sdp, func(video bool) bool {
				p.room.mu.Lock()
				defer p.room.mu.Unlock()
				return ctx.Err() == nil && p.room.game != nil && sender.Camera == key &&
					channels.AllowMedia(p.player.Seat, sender.Seat, video)
			})
		} else {
			pc, answer, err = source.Subscribe(ctx, d.Description.Sdp)
		}
		if err != nil {
			return invalid
		}
		desc = answer
		if m.feeds == nil {
			m.feeds = make(map[string]feed)
		}
		// A restarted camera gets a new ID. Keep at most one feed per live camera.
		active := make(map[string]bool)
		p.room.mu.Lock()
		for _, participant := range p.room.players {
			active[participant.Camera] = true
		}
		p.room.mu.Unlock()
		for existing, old := range m.feeds {
			if existing == key || !active[existing] {
				old.Close()
				delete(m.feeds, existing)
			}
		}
		m.feeds[key] = feed{pc, p.signalStream}
	}

	p.output = c.MediaDescription{Type: c.MessageTypeMediaDescription, MessageID: newMessageID(), CorrelationID: msg.CorrelationID, OccurredAt: now(), Version: c.ProtocolVersion, Data: c.MediaDescriptionData{Description: c.MediaSDP{Type: "answer", Sdp: desc}}}
	return nil
}
