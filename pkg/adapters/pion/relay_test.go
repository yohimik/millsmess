package pion

import (
	"context"
	"errors"
	"testing"

	"github.com/pion/rtp"
	"github.com/pion/webrtc/v4"
)

func TestNegotiationFailures(t *testing.T) {
	r := Relay{Config: webrtc.Configuration{ICEServers: []webrtc.ICEServer{{URLs: []string{"invalid"}}}}}
	if _, err := r.remote(""); err == nil {
		t.Fatal("invalid configuration")
	}
	r = Relay{}
	if _, _, err := (&publication{}).Subscribe(t.Context(), "bad"); err == nil {
		t.Fatal("invalid offer accepted")
	}
	origin, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	defer origin.Close()
	if _, err := answer(t.Context(), origin); err == nil {
		t.Fatal("answered before offer")
	}
	closed, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	closed.Close()
	pub := publication{tracks: []*webrtc.TrackLocalStaticRTP{{}}}
	if _, _, err = pub.forward(t.Context(), closed); err == nil {
		t.Fatal("forwarded on closed transport")
	}
	if _, err = origin.AddTransceiverFromKind(webrtc.RTPCodecTypeVideo); err != nil {
		t.Fatal(err)
	}
	offer, err := origin.CreateOffer(nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err = r.Publish(ctx, offer.SDP, nil); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, _, err = (&publication{}).Subscribe(ctx, offer.SDP); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

type countingWriter struct{ count int }

func (w *countingWriter) Write(b []byte) (int, error)                   { w.count++; return len(b), nil }
func (w *countingWriter) WriteRTP(h *rtp.Header, b []byte) (int, error) { return w.Write(b) }

func TestPacketGate(t *testing.T) {
	dst := &countingWriter{}
	allowed := true
	g := gatedWriter{dst, true, func(video bool) bool { return video && allowed }}
	for _, enabled := range []bool{false, true, false} {
		allowed = enabled
		g.Write([]byte{1})
		g.WriteRTP(&rtp.Header{}, []byte{2})
	}
	if dst.count != 2 {
		t.Fatal(dst.count)
	}
}

func TestFilteredAudioOnly(t *testing.T) {
	r := Relay{}
	if _, _, err := (&publication{}).SubscribeFiltered(t.Context(), "bad", func(bool) bool { return false }); err == nil {
		t.Fatal("bad offer")
	}
	pc, err := webrtc.NewPeerConnection(r.Config)
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	if _, err = pc.AddTransceiverFromKind(webrtc.RTPCodecTypeAudio, webrtc.RTPTransceiverInit{Direction: webrtc.RTPTransceiverDirectionRecvonly}); err != nil {
		t.Fatal(err)
	}
	offer, err := pc.CreateOffer(nil)
	if err != nil {
		t.Fatal(err)
	}
	pub := &publication{relay: r}
	for _, mime := range []string{webrtc.MimeTypeVP8, webrtc.MimeTypeOpus} {
		track, err := webrtc.NewTrackLocalStaticRTP(webrtc.RTPCodecCapability{MimeType: mime}, mime, "camera")
		if err != nil {
			t.Fatal(err)
		}
		pub.tracks = append(pub.tracks, track)
	}
	sub, _, err := pub.SubscribeFiltered(t.Context(), offer.SDP, func(video bool) bool { return !video })
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Close()
	senders := sub.(peer).GetSenders()
	if len(senders) != 1 || senders[0].Track().Kind() != webrtc.RTPCodecTypeAudio {
		t.Fatal("off page video")
	}
}
