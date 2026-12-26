package pion

import (
	"context"
	"errors"
	"testing"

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
