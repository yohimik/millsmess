package host

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/pion/rtcp"
	"github.com/pion/webrtc/v4"
	"github.com/pion/webrtc/v4/pkg/media"
	c "github.com/staringfun/millsmess/pkg/contracts"
)

func videoPeer(t *testing.T) *webrtc.PeerConnection {
	t.Helper()
	pc, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	check(t, err)
	t.Cleanup(func() { pc.Close() })
	return pc
}

func localOffer(t *testing.T, pc *webrtc.PeerConnection) string {
	t.Helper()
	s, err := pc.CreateOffer(nil)
	check(t, err)
	done := webrtc.GatheringCompletePromise(pc)
	check(t, pc.SetLocalDescription(s))
	select {
	case <-done:
		return pc.LocalDescription().SDP
	case <-time.After(5 * time.Second):
		t.Fatal("ICE gathering timeout")
	}
	return ""
}

func TestWebRTCRelay(t *testing.T) {
	a := testRuntime(t)
	r := &room{}
	r.node.Store(a.workers[0])
	makePlayer := func() *peer {
		p := &peer{room: r, attached: true, stream: 1, ticket: string(id())}
		p.player = &participant{peer: p, ID: id()}
		r.players = append(r.players, p.player)
		t.Cleanup(p.media.close)
		return p
	}
	host, other := makePlayer(), makePlayer()
	signal := func(p *peer, q offer) error {
		body, err := json.Marshal(q)
		check(t, err)
		desc := string(body)
		msg := c.WebRTCSignal{Type: "WebRTCSignal", MessageID: id(), CorrelationID: id(), Version: c.ProtocolVersion, OccurredAt: now(), Data: c.WebRTCSignalData{Action: "description", Description: &desc, Ticket: &p.ticket}}
		raw, err := json.Marshal(msg)
		check(t, err)
		return a.dispatch(context.WithValue(t.Context(), peerKey{}, p), p, header{Type: msg.Type}, 2, raw)
	}
	answer := func(p *peer, pc *webrtc.PeerConnection) {
		var s webrtc.SessionDescription
		check(t, json.Unmarshal([]byte(*p.output.(c.WebRTCSignal).Data.Description), &s))
		check(t, pc.SetRemoteDescription(s))
	}
	if err := a.workers[0].WebRTCSignal(context.WithValue(t.Context(), peerKey{}, host), &c.WebRTCSignal{}); err != denied {
		t.Fatal("missing ticket")
	}
	if err := signal(host, offer{SDP: "bad"}); err != invalid {
		t.Fatal("bad SDP", err)
	}
	pub := videoPeer(t)
	keyframe := make(chan struct{})
	feeds := []*webrtc.TrackLocalStaticSample{}
	for _, mime := range []string{webrtc.MimeTypeVP8, webrtc.MimeTypeOpus} {
		track, err := webrtc.NewTrackLocalStaticSample(webrtc.RTPCodecCapability{MimeType: mime}, string(id()), "local")
		check(t, err)
		sender, err := pub.AddTrack(track)
		check(t, err)
		if mime == webrtc.MimeTypeVP8 {
			go func() {
				for {
					packets, _, err := sender.ReadRTCP()
					if err != nil {
						return
					}
					for _, packet := range packets {
						if _, ok := packet.(*rtcp.PictureLossIndication); ok {
							close(keyframe)
							return
						}
					}
				}
			}()
		}
		feeds = append(feeds, track)
	}
	sdp := localOffer(t, pub)
	check(t, signal(host, offer{SDP: sdp}))
	check(t, signal(host, offer{SDP: sdp}))
	answer(host, pub)
	sub := videoPeer(t)
	got := make(chan webrtc.RTPCodecType, 2)
	sub.OnTrack(func(track *webrtc.TrackRemote, _ *webrtc.RTPReceiver) {
		if pkt, _, err := track.ReadRTP(); err == nil && len(pkt.Payload) > 0 {
			got <- track.Kind()
		}
	})
	for _, kind := range []webrtc.RTPCodecType{webrtc.RTPCodecTypeVideo, webrtc.RTPCodecTypeAudio} {
		_, err := sub.AddTransceiverFromKind(kind, webrtc.RTPTransceiverInit{Direction: webrtc.RTPTransceiverDirectionRecvonly})
		check(t, err)
	}
	recv := offer{Source: "missing", SDP: localOffer(t, sub)}
	if err := signal(other, recv); err != invalid {
		t.Fatal("unknown source", err)
	}
	recv.Source = host.player.Camera
	check(t, signal(other, recv))
	check(t, signal(other, recv))
	answer(other, sub)
	if len(other.media.feeds) != 1 {
		t.Fatal("duplicate feed")
	}
	tick := time.NewTicker(30 * time.Millisecond)
	defer tick.Stop()
	timeout := time.After(8 * time.Second)
	seen := map[webrtc.RTPCodecType]bool{}
	for len(seen) < 2 {
		select {
		case kind := <-got:
			seen[kind] = true
		case <-tick.C:
			for _, track := range feeds {
				check(t, track.WriteSample(media.Sample{Data: []byte{0x10, 0x45, 0x23, 0x42}, Duration: 30 * time.Millisecond}))
			}
		case <-timeout:
			t.Fatal("media relay timeout", pub.ConnectionState(), sub.ConnectionState(), seen)
		}
	}
	select {
	case <-keyframe:
	case <-timeout:
		t.Fatal("missing video keyframe request")
	}
	check(t, signal(host, offer{Source: "off"}))
	check(t, signal(other, offer{Source: "off"}))
	if host.player.Camera != "" || host.media.publisher != nil || len(other.media.feeds) != 0 {
		t.Fatal("video still active")
	}
}
