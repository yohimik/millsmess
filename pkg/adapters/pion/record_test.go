package pion

import (
	"bytes"
	"encoding/binary"
	"strings"
	"testing"
	"time"

	"github.com/pion/rtp"
	"github.com/pion/webrtc/v4"
)

func TestParts(t *testing.T) {
	at := time.Now()
	for codec, container := range map[string]string{"opus": "ogg", "pcmu": "mulaw", "pcma": "alaw", "g722": "g722", "vp8": "ivf", "vp9": "ivf", "av1": "ivf", "h264": "h264", "h265": "h265"} {
		video := container == "ivf" || strings.HasPrefix(codec, "h")
		f, err := (Format{Codec: codec}).Resolve(video)
		if err != nil || f.Container != container {
			t.Fatal(f, err)
		}
		if _, err := (Format{Codec: codec, Container: "mp4"}).Resolve(video); err == nil {
			t.Fatal(codec)
		}
		p := NewPart(f, at)
		pkt := &rtp.Packet{Header: rtp.Header{Version: 2, Marker: true}, Payload: []byte{0xf8, 0xff, 0xfe}}
		if codec == "vp8" {
			pkt.Payload = []byte{16, 0, 0, 0, 157, 1, 42, 64, 1, 240, 0}
		}
		_ = p.Add(at, pkt)
		b := p.Finish()
		if codec == "vp8" && (len(b) != 54 || string(b[:4]) != "DKIF" || binary.LittleEndian.Uint32(b[24:]) != 1 || binary.LittleEndian.Uint16(b[12:]) != 320) {
			t.Fatal(b)
		}
		if codec == "opus" && !bytes.HasPrefix(b, []byte("OggS")) {
			t.Fatal(b)
		}
		p = NewPart(Format{codec, "rtpdump"}, at)
		if err := p.Add(at, pkt); err != nil || !bytes.HasPrefix(p.Finish(), []byte("#!rtpplay")) {
			t.Fatal(err)
		}
	}
}

func TestPublisherSelection(t *testing.T) {
	pc, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	for _, k := range []webrtc.RTPCodecType{webrtc.RTPCodecTypeAudio, webrtc.RTPCodecTypeVideo} {
		if _, err := pc.AddTransceiverFromKind(k, webrtc.RTPTransceiverInit{Direction: webrtc.RTPTransceiverDirectionSendonly}); err != nil {
			t.Fatal(err)
		}
	}
	offer, err := pc.CreateOffer(nil)
	if err != nil {
		t.Fatal(err)
	}
	r := Relay{Video: Format{Codec: "vp9"}, Audio: Format{Codec: "pcmu"}}
	pub, answer, err := r.Publish(t.Context(), offer.SDP, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer pub.Close()
	if !strings.Contains(answer, "VP9/90000") || !strings.Contains(answer, "PCMU/8000") || strings.Contains(answer, "VP8/90000") {
		t.Fatal(answer)
	}
	pub.(*publication).Tap(func(bool, *rtp.Packet) {})
	r.Video.Codec = "invalid"
	if _, _, err = r.Publish(t.Context(), offer.SDP, nil); err == nil {
		t.Fatal("invalid codec")
	}
}

func TestPadOpus(t *testing.T) {
	at := time.Now()
	p := NewPart(Format{"opus", "ogg"}, at)
	if p.PadOpus(-1) == nil || p.PadOpus(11*time.Minute) == nil || NewPart(Format{"vp8", "ivf"}, at).PadOpus(0) == nil {
		t.Fatal("invalid padding accepted")
	}
	if err := p.PadOpus(0); err != nil || p.opusSamples != 3840 {
		t.Fatal("decoder pre-skip", p.opusSamples, err)
	}
	// A ten millisecond packet followed by a twenty millisecond packet.
	for _, toc := range []byte{0xf0, 0xf8} {
		if err := p.Add(at, &rtp.Packet{Payload: []byte{toc, 0xff, 0xfe}}); err != nil {
			t.Fatal(err)
		}
	}
	if p.opusSamples != 3840+1440 {
		t.Fatal("lost variable packet duration", p.opusSamples)
	}
	if err := p.PadOpus(1030 * time.Millisecond); err != nil || p.opusSamples != 3840+1440+48000 {
		t.Fatal("incorrect gap", p.opusSamples, err)
	}
	before := p.Len()
	if err := p.PadOpus(time.Second); err != nil || p.Len() != before {
		t.Fatal("padded twice", err)
	}
}
