// Package pion negotiates one upstream and independent receive-only WebRTC feeds.
package pion

import (
	"context"
	"errors"
	"io"
	"net"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/pion/rtcp"
	"github.com/pion/rtp"
	"github.com/pion/webrtc/v4"

	c "github.com/yohimik/millsmess/pkg/contracts"
	"github.com/yohimik/millsmess/pkg/ports"
)

type Relay struct {
	Config webrtc.Configuration
	api    *webrtc.API
}

// Listen shares one port for UDP and passive ICE-TCP across every publisher and feed.
// An advertised address handles a public IP mapped 1:1 to the listener.
func Listen(addr, advertised string) (Relay, io.Closer, error) {
	var se webrtc.SettingEngine
	if advertised != "" {
		if net.ParseIP(advertised).To4() == nil {
			return Relay{}, nil, errors.New("expected an IPv4 ICE address")
		}
		se.SetNAT1To1IPs([]string{advertised}, webrtc.ICECandidateTypeHost)
	}
	l, u, err := listenPair(addr, net.ListenPacket)
	if err != nil {
		return Relay{}, nil, err
	}
	tcp := webrtc.NewICETCPMux(nil, l, 8192)
	udp := webrtc.NewICEUDPMux(nil, u)
	se.SetNetworkTypes([]webrtc.NetworkType{webrtc.NetworkTypeTCP4, webrtc.NetworkTypeUDP4})
	se.SetICETCPMux(tcp)
	se.SetICEUDPMux(udp)
	return Relay{api: webrtc.NewAPI(webrtc.WithSettingEngine(se))}, multiplexers{udp, tcp}, nil
}

// The OS picks ephemeral TCP and UDP ports independently. When requesting
// port zero, retry a TCP allocation if the same UDP port is already in use.
func listenPair(addr string, packet func(string, string) (net.PacketConn, error)) (net.Listener, net.PacketConn, error) {
	_, port, _ := net.SplitHostPort(addr)
	for attempt := 1; ; attempt++ {
		l, err := net.Listen("tcp4", addr)
		if err != nil {
			return nil, nil, err
		}
		u, err := packet("udp4", l.Addr().String())
		if err == nil {
			return l, u, nil
		}
		l.Close()
		if port != "0" || !errors.Is(err, syscall.EADDRINUSE) || attempt >= 8 {
			return nil, nil, err
		}
	}
}

type multiplexers struct{ udp, tcp io.Closer }

func (m multiplexers) Close() error { return errors.Join(m.udp.Close(), m.tcp.Close()) }

type peer struct{ *webrtc.PeerConnection }

func (p peer) AddCandidate(c ports.Candidate) error {
	init := webrtc.ICECandidateInit{Candidate: c.Candidate, SDPMid: c.SdpMid, UsernameFragment: c.UsernameFragment}
	if c.SdpMLineIndex != nil {
		index := uint16(*c.SdpMLineIndex)
		init.SDPMLineIndex = &index
	}
	return p.AddICECandidate(init)
}

type publication struct {
	peer
	relay    Relay
	tracks   []*webrtc.TrackLocalStaticRTP
	state    atomic.Pointer[webrtc.DataChannel]
	revision atomic.Uint64
}

func (r Relay) remote(sdp string) (*webrtc.PeerConnection, error) {
	api := r.api
	if api == nil {
		api = webrtc.NewAPI()
	}
	pc, err := api.NewPeerConnection(r.Config)
	if err != nil {
		return nil, err
	}
	if err = pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeOffer, SDP: sdp}); err != nil {
		pc.Close()
		return nil, err
	}
	return pc, nil
}

func (r Relay) Publish(ctx context.Context, sdp string, receive func([]byte)) (ports.Publication, string, error) {
	pc, err := r.remote(sdp)
	if err != nil {
		return nil, "", err
	}
	pub := &publication{peer: peer{pc}, relay: r}
	if receive != nil {
		pc.OnDataChannel(func(dc *webrtc.DataChannel) {
			retries := dc.MaxRetransmits()
			if dc.Label() == "state" && dc.Ordered() && retries == nil && dc.MaxPacketLifeTime() == nil && pub.state.CompareAndSwap(nil, dc) {
				dc.OnMessage(func(m webrtc.DataChannelMessage) {
					if !m.IsString && len(m.Data) == 1 && m.Data[0] == 0xff {
						pub.revision.Add(1)
					}
				})
				return
			}
			if dc.Label() != "input" || dc.Ordered() || retries == nil || *retries != 0 {
				_ = dc.Close()
				return
			}
			dc.OnMessage(func(m webrtc.DataChannelMessage) {
				if !m.IsString && len(m.Data) > 4 && len(m.Data) <= 1200 {
					receive(m.Data)
				}
			})
		})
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
	pub.tracks = tracks
	return pub, desc, nil
}

func (p *publication) StateRevision() uint64 { return p.revision.Load() }

func (p *publication) SendState(data []byte) bool {
	dc := p.state.Load()
	return dc != nil && dc.ReadyState() == webrtc.DataChannelStateOpen && dc.BufferedAmount() < 4096 && dc.Send(data) == nil
}

func (p *publication) Subscribe(ctx context.Context, sdp string) (ports.MediaPeer, string, error) {
	pc, err := p.relay.remote(sdp)
	if err != nil {
		return nil, "", err
	}
	return p.forward(ctx, pc)
}

func (p *publication) forward(ctx context.Context, pc *webrtc.PeerConnection) (ports.MediaPeer, string, error) {
	return p.forwardTracks(ctx, pc, nil)
}

// SubscribeFiltered can negotiate audio on its own for off-page publishers.
func (p *publication) SubscribeFiltered(ctx context.Context, sdp string, allow func(bool) bool) (ports.MediaPeer, string, error) {
	pc, err := p.relay.remote(sdp)
	if err != nil {
		return nil, "", err
	}
	return p.forwardTracks(ctx, pc, allow)
}

type gatedTrack struct {
	*webrtc.TrackLocalStaticRTP
	allow func(bool) bool
}

type gatedContext struct {
	webrtc.TrackLocalContext
	writer webrtc.TrackLocalWriter
}

func (c gatedContext) WriteStream() webrtc.TrackLocalWriter { return c.writer }

type gatedWriter struct {
	writer webrtc.TrackLocalWriter
	video  bool
	allow  func(bool) bool
}

func (g gatedWriter) WriteRTP(h *rtp.Header, b []byte) (int, error) {
	if !g.allow(g.video) {
		return len(b), nil
	}
	return g.writer.WriteRTP(h, b)
}
func (g gatedWriter) Write(b []byte) (int, error) {
	if !g.allow(g.video) {
		return len(b), nil
	}
	return g.writer.Write(b)
}
func (t gatedTrack) Bind(c webrtc.TrackLocalContext) (webrtc.RTPCodecParameters, error) {
	return t.TrackLocalStaticRTP.Bind(gatedContext{c, gatedWriter{c.WriteStream(), t.Kind() == webrtc.RTPCodecTypeVideo, t.allow}})
}

func (p *publication) forwardTracks(ctx context.Context, pc *webrtc.PeerConnection, allow func(bool) bool) (ports.MediaPeer, string, error) {
	for _, track := range p.tracks {
		var local webrtc.TrackLocal = track
		if allow != nil {
			offered := false
			for _, tr := range pc.GetTransceivers() {
				if tr.Kind() == track.Kind() {
					offered = true
					break
				}
			}
			if !offered || track.Kind() == webrtc.RTPCodecTypeVideo && !allow(true) {
				continue
			}
			local = &gatedTrack{track, allow}
		}
		sender, err := pc.AddTrack(local)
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
	return peer{pc}, desc, nil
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
	return pc.LocalDescription().SDP, nil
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

// Game accepts only the two data-channel modes negotiated by session clients.
func (r Relay) Game(ctx context.Context, sdp string, receive func(c.SessionTransport, []byte, ports.GameSend)) (ports.MediaPeer, string, error) {
	pc, err := r.remote(sdp)
	if err != nil {
		return nil, "", err
	}
	pc.OnDataChannel(func(dc *webrtc.DataChannel) {
		mode := c.SessionTransport(dc.Label())
		retries := dc.MaxRetransmits()
		ordered := mode == c.SessionTransportWebrtcOrdered && dc.Ordered() && retries == nil
		unordered := mode == c.SessionTransportWebrtcUnordered && !dc.Ordered() && retries != nil && *retries == 0
		if (!ordered && !unordered) || dc.MaxPacketLifeTime() != nil {
			dc.Close()
			return
		}
		send := func(data []byte) bool { return dc.BufferedAmount() < 8192 && dc.Send(data) == nil }
		dc.OnMessage(func(msg webrtc.DataChannelMessage) {
			if !msg.IsString && len(msg.Data) <= 1200 {
				receive(mode, msg.Data, send)
			}
		})
	})
	desc, err := answer(ctx, pc)
	if err != nil {
		pc.Close()
		return nil, "", err
	}
	return peer{pc}, desc, nil
}
