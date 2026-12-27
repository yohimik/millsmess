//go:build mme_dev

package integration_test

import (
	c "github.com/yohimik/millsmess/pkg/contracts"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/pion/rtcp"
	"github.com/pion/webrtc/v4"
	"github.com/pion/webrtc/v4/pkg/media"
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

type offer struct {
	Source string `json:"source"`
	SDP    string `json:"sdp"`
}

type videoClient struct {
	client
	ticket string
	answer string
}

func (p *videoClient) camera() string {
	for {
		s := p.state("0", 2)
		if s.Players[0].Camera != "" {
			return s.Players[0].Camera
		}
	}
}

func TestWebRTCRelay(t *testing.T) {
	srv := httptest.NewServer(local(t))
	defer srv.Close()
	host := &videoClient{client: guest(t, srv.URL)}
	code := host.query(c.MessageTypeCreateRoom, object{"gameId": "counter", "regionId": "local", "idempotencyKey": id(), "settings": object{"visibility": "unlisted", "maxPlayers": 2, "maxSpectators": 0}})["roomId"]
	host.query(c.MessageTypeStartSession, object{"roomId": code, "idempotencyKey": id()})
	host.ticket = host.join(code)
	other := &videoClient{client: guest(t, srv.URL)}
	other.ticket = other.join(code)
	signal := func(p *videoClient, q offer) string {
		if q.Source == "off" {
			p.command(2, c.MessageTypeStopMedia, object{"ticket": p.ticket})
			return ""
		}
		desc := object{"type": "offer", "sdp": q.SDP}
		if q.Source != "" {
			desc["source"] = q.Source
		}
		p.command(2, c.MessageTypeMediaDescription, object{"description": desc, "ticket": p.ticket})
		for {
			stream, name, fields := p.packet()
			if stream == 1 {
				continue
			}
			if name != c.MessageTypeMediaDescription || stream != 2 {
				t.Fatal(name)
			}
			if e, ok := fields["error"].(object); ok {
				return e["code"].(string)
			}
			answer := fields["description"].(object)
			if answer["type"] != "answer" {
				t.Fatal("not an answer")
			}
			p.answer = answer["sdp"].(string)
			return ""
		}
	}
	answer := func(p *videoClient, pc *webrtc.PeerConnection) {
		check(t, pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: p.answer}))
	}
	if err := signal(host, offer{SDP: "bad"}); err != "message-invalid" {
		t.Fatal(err)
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
	if err := signal(host, offer{SDP: sdp}); err != "" {
		t.Fatal(err)
	}
	if err := signal(host, offer{SDP: sdp}); err != "" {
		t.Fatal(err)
	}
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
	if err := signal(other, recv); err != "message-invalid" {
		t.Fatal("unknown source", err)
	}
	// The signaling loop may have consumed the only camera change.
	host.resync()
	recv.Source = host.camera()
	if err := signal(other, recv); err != "" {
		t.Fatal(err)
	}
	if err := signal(other, recv); err != "" {
		t.Fatal(err)
	}
	answer(other, sub)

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
	if err := signal(host, offer{Source: "off"}); err != "" {
		t.Fatal(err)
	}
	if err := signal(other, offer{Source: "off"}); err != "" {
		t.Fatal(err)
	}

	for host.state("0", 2).Players[0].Camera != "" {
	}
}
