package pion

import (
	"bytes"
	"encoding/binary"
	"errors"
	"net"
	"strings"
	"time"

	"github.com/pion/rtp"
	"github.com/pion/webrtc/v4"
	"github.com/pion/webrtc/v4/pkg/media"
	"github.com/pion/webrtc/v4/pkg/media/h264writer"
	"github.com/pion/webrtc/v4/pkg/media/h265writer"
	"github.com/pion/webrtc/v4/pkg/media/ivfwriter"
	"github.com/pion/webrtc/v4/pkg/media/oggwriter"
	"github.com/pion/webrtc/v4/pkg/media/rtpdump"
)

// Format selects a live codec and its native recording format.
type Format struct{ Codec, Container string }

func (f Format) Resolve(video bool) (Format, error) {
	if f.Codec == "" {
		f.Codec = "opus"
		if video {
			f.Codec = "vp8"
		}
	}
	ext := map[string]string{"opus": "ogg", "pcmu": "mulaw", "pcma": "alaw", "g722": "g722"}[f.Codec]
	if video {
		ext = map[string]string{"vp8": "ivf", "vp9": "ivf", "av1": "ivf", "h264": "h264", "h265": "h265"}[f.Codec]
	}
	if f.Container == "" {
		f.Container = ext
	}
	if ext == "" || f.Container != ext && f.Container != "rtpdump" {
		return Format{}, errors.New("unsupported Pion codec/container: " + f.Codec + "/" + f.Container)
	}
	return f, nil
}

func (r Relay) tracks(pc *webrtc.PeerConnection) ([]*webrtc.TrackLocalStaticRTP, error) {
	var tracks []*webrtc.TrackLocalStaticRTP
	for _, tr := range pc.GetTransceivers() {
		video := tr.Kind() == webrtc.RTPCodecTypeVideo
		format := r.Audio
		if video {
			format = r.Video
		}
		f, err := format.Resolve(video)
		if err != nil {
			return nil, err
		}
		kind := tr.Kind().String()
		receiver := tr.Receiver()
		if receiver == nil {
			return nil, errors.New("publisher requires a sending transceiver")
		}
		for _, codec := range receiver.GetParameters().Codecs {
			if strings.EqualFold(codec.MimeType, kind+"/"+f.Codec) {
				if err := tr.SetCodecPreferences([]webrtc.RTPCodecParameters{codec}); err != nil {
					return nil, err
				}
				track, _ := webrtc.NewTrackLocalStaticRTP(codec.RTPCodecCapability, kind, "camera")
				tracks = append(tracks, track)
				break
			}
		}
	}
	if len(tracks) != len(pc.GetTransceivers()) {
		return nil, errors.New("publisher did not offer configured media codec")
	}
	return tracks, nil
}

// Tap receives borrowed RTP before fanout. Retain only an authorized copy.
type Tap func(video bool, packet *rtp.Packet)

func (p *publication) Tap(fn Tap) { p.tap.Store(&fn) }

// Part accumulates one bounded segment. The caller also limits the total
// incoming RTP bytes, including fragmented frames buffered by Pion.
type Part struct {
	bytes.Buffer
	format Format
	writer media.Writer
	dump   *rtpdump.Writer
	start  time.Time
	frames uint32
}

func NewPart(f Format, at time.Time) *Part {
	p := &Part{format: f, start: at}
	switch f.Container {
	case "rtpdump":
		p.dump, _ = rtpdump.NewWriter(&p.Buffer, rtpdump.Header{Start: at, Source: net.IPv4zero})
	case "ogg":
		p.writer, _ = oggwriter.NewWith(&p.Buffer, 48000, 2)
	case "ivf":
		p.writer, _ = ivfwriter.NewWith(&p.Buffer, ivfwriter.WithCodec("video/"+strings.ToUpper(f.Codec)), ivfwriter.WithFrameRate(1, 90000), ivfwriter.WithDirectPTS())
	case "h264":
		p.writer = h264writer.NewWith(&p.Buffer)
	case "h265":
		p.writer = h265writer.NewWith(&p.Buffer)
	}
	return p
}

func (p *Part) Add(at time.Time, packet *rtp.Packet) error {
	if p.dump != nil {
		data, err := packet.Marshal()
		if err != nil {
			return err
		}
		return p.dump.WritePacket(rtpdump.Packet{Payload: data, Offset: at.Sub(p.start)})
	}
	if p.writer == nil {
		_, err := p.Write(packet.Payload)
		return err
	}
	before := p.Len()
	err := p.writer.WriteRTP(packet)
	if p.Len() > before {
		p.frames++
	}
	return err
}

func (p *Part) Finish() []byte {
	if p.writer != nil {
		if p.writer.Close() != nil || p.frames == 0 {
			return nil
		}
		if p.format.Container == "ivf" {
			// A non-seekable writer cannot patch the IVF header on Close.
			b := p.Bytes()
			binary.LittleEndian.PutUint32(b[24:], p.frames)
			if p.format.Codec == "vp8" && len(b) >= 54 {
				copy(b[12:16], b[50:54])
			}
		}
	}
	return p.Bytes()
}
