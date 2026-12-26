package main

import (
	"context"
	"encoding/json"
	"io"
	"time"

	"github.com/pion/rtcp"
	"github.com/pion/webrtc/v4"
	c "github.com/staringfun/millsmess/pkg/contracts"
)

// Each player may publish one camera/microphone pair. Other players negotiate
// receive-only peers for that pair, so publishing bandwidth stays constant.
type conference struct {
	publisher *webrtc.PeerConnection
	feeds     map[string]*webrtc.PeerConnection
	tracks    []*webrtc.TrackLocalStaticRTP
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
		p.room.mu.Unlock()
		m.close()
		return nil
	}
	pc, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		return invalid
	}
	answer, tracks, err := p.negotiate(ctx, pc, q)
	if err != nil {
		pc.Close()
		return invalid
	}
	if q.Source == "" {
		p.room.mu.Lock()
		old := m.publisher
		m.publisher = pc
		m.tracks = tracks
		p.player.Camera = string(id())
		p.room.mu.Unlock()
		if old != nil {
			old.Close()
		}
	} else {
		if m.feeds == nil {
			m.feeds = make(map[string]*webrtc.PeerConnection)
		}
		// A restarted camera gets a new ID. Keep at most one feed per live camera.
		active := make(map[string]bool)
		p.room.mu.Lock()
		for _, pilot := range p.room.pilots {
			active[pilot.Camera] = true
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
	desc := string(answer)
	p.output = c.WebRTCSignal{Type: "WebRTCSignal", MessageID: id(), CorrelationID: msg.CorrelationID, OccurredAt: now(), Version: c.ProtocolVersion, Data: c.WebRTCSignalData{Action: "description", Description: &desc}}
	return nil
}
func (p *peer) negotiate(ctx context.Context, pc *webrtc.PeerConnection, q offer) ([]byte, []*webrtc.TrackLocalStaticRTP, error) {
	if err := pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeOffer, SDP: q.SDP}); err != nil {
		return nil, nil, err
	}
	var tracks []*webrtc.TrackLocalStaticRTP
	if q.Source == "" {
		video, _ := webrtc.NewTrackLocalStaticRTP(webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeVP8, ClockRate: 90000}, "video", "camera")
		audio, _ := webrtc.NewTrackLocalStaticRTP(webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeOpus, ClockRate: 48000, Channels: 2}, "audio", "camera")
		tracks = []*webrtc.TrackLocalStaticRTP{video, audio}
		pc.OnTrack(func(t *webrtc.TrackRemote, _ *webrtc.RTPReceiver) {
			target := audio
			if t.Kind() == webrtc.RTPCodecTypeVideo {
				target = video
				go keyframes(pc, t.SSRC())
			}
			for {
				pkt, _, err := t.ReadRTP()
				if err != nil {
					return
				}
				target.WriteRTP(pkt)
			}
		})
	} else {
		r := p.room
		r.mu.Lock()
		for _, player := range r.pilots {
			if player.Camera == q.Source && player != p.player {
				tracks = player.peer.media.tracks
			}
		}
		r.mu.Unlock()
		if tracks == nil {
			return nil, nil, denied
		}
		for _, track := range tracks {
			sender, err := pc.AddTrack(track)
			if err != nil {
				return nil, nil, err
			}
			go drain(sender)
		}
	}
	answer, err := pc.CreateAnswer(nil)
	if err != nil {
		return nil, nil, err
	}
	gathered := webrtc.GatheringCompletePromise(pc)
	if err = pc.SetLocalDescription(answer); err != nil {
		return nil, nil, err
	}
	select {
	case <-ctx.Done():
		return nil, nil, ctx.Err()
	case <-time.After(5 * time.Second):
		return nil, nil, invalid
	case <-gathered:
	}
	data, _ := json.Marshal(pc.LocalDescription())
	return data, tracks, nil
}

func drain(s *webrtc.RTPSender) {
	buf := make([]byte, 1500)
	for {
		if _, _, err := s.Read(buf); err != nil {
			return
		}
	}
}
func keyframes(pc *webrtc.PeerConnection, ssrc webrtc.SSRC) {
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	for range tick.C {
		if pc.ConnectionState() == webrtc.PeerConnectionStateClosed {
			return
		}
		err := pc.WriteRTCP([]rtcp.Packet{&rtcp.PictureLossIndication{MediaSSRC: uint32(ssrc)}})
		if err == io.ErrClosedPipe {
			return
		}
	}
}
