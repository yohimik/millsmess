// Package pion negotiates one upstream and independent receive-only WebRTC feeds.
package pion

import (
	"context"
	"encoding/json"
	"io"
	"time"

	"github.com/pion/rtcp"
	"github.com/pion/webrtc/v4"

	"github.com/staringfun/millsmess/pkg/ports"
)

type Relay struct{ Config webrtc.Configuration }
type publication struct {
	*webrtc.PeerConnection
	relay  Relay
	tracks []*webrtc.TrackLocalStaticRTP
}

func (r Relay) remote(sdp string) (*webrtc.PeerConnection, error) {
	pc, err := webrtc.NewPeerConnection(r.Config)
	if err != nil {
		return nil, err
	}
	if err = pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeOffer, SDP: sdp}); err != nil {
		pc.Close()
		return nil, err
	}
	return pc, nil
}

func (r Relay) Publish(ctx context.Context, sdp string) (ports.Publication, string, error) {
	pc, err := r.remote(sdp)
	if err != nil {
		return nil, "", err
	}
	video, _ := webrtc.NewTrackLocalStaticRTP(webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeVP8, ClockRate: 90000}, "video", "camera")
	audio, _ := webrtc.NewTrackLocalStaticRTP(webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeOpus, ClockRate: 48000, Channels: 2}, "audio", "camera")
	tracks := []*webrtc.TrackLocalStaticRTP{video, audio}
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
	desc, err := answer(ctx, pc)
	if err != nil {
		pc.Close()
		return nil, "", err
	}
	return &publication{pc, r, tracks}, desc, nil
}

func (p *publication) Subscribe(ctx context.Context, sdp string) (io.Closer, string, error) {
	pc, err := p.relay.remote(sdp)
	if err != nil {
		return nil, "", err
	}
	return p.forward(ctx, pc)
}

func (p *publication) forward(ctx context.Context, pc *webrtc.PeerConnection) (io.Closer, string, error) {
	for _, track := range p.tracks {
		sender, err := pc.AddTrack(track)
		if err != nil {
			pc.Close()
			return nil, "", err
		}
		go drain(sender)
	}
	desc, err := answer(ctx, pc)
	if err != nil {
		pc.Close()
		return nil, "", err
	}
	return pc, desc, nil
}

func answer(ctx context.Context, pc *webrtc.PeerConnection) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	answer, err := pc.CreateAnswer(nil)
	if err != nil {
		return "", err
	}
	gathered := webrtc.GatheringCompletePromise(pc)
	if err = pc.SetLocalDescription(answer); err != nil {
		return "", err
	}
	select {
	case <-ctx.Done():
	case <-gathered:
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	data, _ := json.Marshal(pc.LocalDescription())
	return string(data), nil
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
		if pc.ConnectionState() == webrtc.PeerConnectionStateClosed || pc.WriteRTCP([]rtcp.Packet{&rtcp.PictureLossIndication{MediaSSRC: uint32(ssrc)}}) != nil {
			return
		}
	}
}
