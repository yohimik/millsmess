package engine

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	jitter "math/rand/v2"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pion/rtp"
	"github.com/yohimik/millsmess/pkg/adapters/objectstore"
	"github.com/yohimik/millsmess/pkg/adapters/pion"
	c "github.com/yohimik/millsmess/pkg/contracts"
)

// One capture queue per live session preserves order across worker moves.
// The process-wide queue bounds parallel FFmpeg processes and storage calls.
type recorder struct {
	RecordingConfig
	encrypted         bool
	events            *outcomes
	pub               *rsa.PublicKey
	jobs              chan func()
	sessions, workers sync.WaitGroup
	pending, buffered atomic.Int64
	ctx               context.Context
	cancel            context.CancelFunc
}

type event struct {
	At          time.Time
	Epoch, Tick int64
	Kind        string
	Player      c.PlayerID
}
type track struct {
	Start            time.Time
	Codec, Container string
	data             []byte
	writer           *pion.Part
}
type segment struct {
	Player     c.PlayerID
	Epoch      int64
	Start, End time.Time
	Tracks     []track
	Bytes      int
	Key        string
	SHA256     [32]byte
	Output     *Transcode `json:",omitempty"`
	camera     string
	visible    []cameraSpan
	lastAudio  time.Time
}
type history struct {
	RecordingID, RoomID, SessionID, GameID, Build string
	StartedAt, EndedAt                            time.Time
	Events                                        []event
	Parts                                         []segment
	Gaps                                          int64
	State                                         string
}

type capture struct {
	*recorder
	history
	packets  chan frame
	envelope objectstore.Envelope
	dropped  atomic.Bool
	gaps     atomic.Int64
	uploads  sync.WaitGroup
	mu       sync.Mutex // protects completed parts
}
type frame struct {
	event
	camera    string
	video     bool
	cameraOff bool
	micOff    bool
	packet    *rtp.Packet
}

func newRecorder(cfg RecordingConfig, key *rsa.PublicKey) *recorder {
	ctx, cancel := context.WithCancel(context.Background())
	rec := &recorder{RecordingConfig: cfg, encrypted: cfg.encrypt(), pub: key, jobs: make(chan func(), cfg.UploadQueue), ctx: ctx, cancel: cancel}
	for range cfg.Workers {
		rec.workers.Go(func() {
			for job := range rec.jobs {
				job()
			}
		})
	}
	return rec
}

func (p *pool) stopRecording() {
	p.mu.Lock()
	rec := p.recorder
	p.recorder = nil
	for _, r := range p.rooms {
		r.mu.Lock()
		r.finishRecording()
		r.mu.Unlock()
	}
	p.mu.Unlock()
	timer := time.AfterFunc(30*time.Second, rec.cancel)
	defer timer.Stop()
	rec.sessions.Wait()
	close(rec.jobs)
	rec.workers.Wait()
	if rec.events != nil {
		close(rec.events.queue)
		<-rec.events.done
	}
	rec.cancel()
	rec.Store.Close()
}

// Called only under pool and room locks after verified admission.
func (p *pool) startRecording(r *room) {
	if p.recorder == nil || r.capture != nil {
		return
	}
	rec := p.recorder
	h := history{RecordingID: rand.Text(), RoomID: string(r.code), SessionID: string(r.session), GameID: p.profile.GameID, Build: p.profile.GameBuild, StartedAt: time.Now().UTC()}
	r.capture = &capture{recorder: rec, history: h, packets: make(chan frame, rec.PacketQueue)}
	rec.pending.Add(1)
	rec.sessions.Go(r.capture.run)
}

func (r *room) finishRecording() {
	if r.capture != nil {
		close(r.capture.packets)
		r.capture = nil
	}
}

func (r *room) record(kind string, id c.PlayerID) {
	if h := r.capture; h != nil {
		if len(h.Events) < 8192 {
			h.Events = append(h.Events, event{time.Now().UTC(), r.epoch, r.game.Tick(), kind, id})
		} else {
			h.drop()
		}
	}
}

// The publisher identity and camera generation come from Engine. Games with
// private channels must explicitly authorize the recorder's public scope.
func (p *peer) recordPacket(camera string, video bool, pkt *rtp.Packet) {
	r := p.room
	r.mu.Lock()
	defer r.mu.Unlock()
	h := r.capture
	if h == nil || p.player.Camera != camera || len(pkt.Payload) == 0 {
		return
	}
	var cameraOff, micOff bool
	if ch := r.game.Channels(); ch != nil {
		policy, ok := ch.(interface{ AllowRecording(int, bool) bool })
		if !ok || !policy.AllowRecording(p.player.Seat, video) {
			return
		}
		if h.FFmpeg != nil {
			cameraOff = !video && h.FFmpeg.BlackFrameRate > 0 && !policy.AllowRecording(p.player.Seat, true)
			micOff = video && h.Audio.Container == "ogg" && !policy.AllowRecording(p.player.Seat, false)
		}
	}
	if len(h.packets) == cap(h.packets) {
		h.drop()
		return
	}
	f := frame{event: event{At: time.Now().UTC(), Epoch: r.epoch, Player: p.Player}, camera: camera, video: video, cameraOff: cameraOff, micOff: micOff, packet: pkt.Clone()}
	// All producers hold r.mu. Only the consumer can change depth here.
	h.packets <- f
}

func (h *capture) drop() {
	h.gaps.Add(1)
	h.dropped.Store(true)
}

func (h *capture) run() {
	defer h.pending.Add(-1)
	if h.encrypted {
		var err error
		h.envelope, err = objectstore.NewEnvelope(h.pub)
		if err != nil {
			h.failed(nil, "capture", "key-wrap", "")
			log.Print("recording key wrap failed")
			return
		}
	}
	active := make(map[c.PlayerID]*segment)
	duration := time.Duration(h.SegmentSeconds) * time.Second
	timer := time.NewTicker(time.Second)
	defer timer.Stop()
captureLoop:
	for {
		var f frame
		select {
		case now := <-timer.C:
			for id, s := range active {
				if now.Sub(s.Start) >= duration {
					h.flush(s)
					delete(active, id)
				}
			}
			continue
		case packet, ok := <-h.packets:
			if !ok {
				break captureLoop
			}
			f = packet
		}

		s := active[f.Player]
		if s != nil && (s.camera != f.camera || s.Epoch != f.Epoch || f.At.Sub(s.Start) >= duration || s.Bytes >= 16<<20 || len(s.visible) >= 128) {
			h.flush(s)
			delete(active, f.Player)
			s = nil
		}
		size := f.packet.MarshalSize()
		if h.buffered.Add(int64(size)) > 512<<20 {
			h.buffered.Add(-int64(size))
			h.drop()
			continue
		}
		if s == nil {
			s = &segment{Player: f.Player, Start: f.At, Epoch: f.Epoch, camera: f.camera}
			active[f.Player] = s
		}
		s.End = f.At
		s.Bytes += size
		format := h.Audio
		if f.video {
			format = h.Video
		}
		var writer *pion.Part
		for _, t := range s.Tracks {
			if t.Codec == format.Codec {
				writer = t.writer
			}
		}
		if writer == nil {
			writer = pion.NewPart(format, f.At)
			s.Tracks = append(s.Tracks, track{Start: f.At, Codec: format.Codec, Container: format.Container, writer: writer})
		}
		if f.micOff {
			s.lastAudio = time.Time{}
		}
		if h.FFmpeg != nil && format.Container == "ogg" {
			// Re-anchor at a microphone start or a gap longer than the
			// maximum Opus packet. Ignore ordinary packet arrival jitter.
			if s.lastAudio.IsZero() || f.At.Sub(s.lastAudio) > 120*time.Millisecond {
				if writer.PadOpus(f.At.Sub(s.Start)) != nil {
					h.drop()
					continue
				}
			}
			s.lastAudio = f.At
		}
		timedVideo := f.video && h.FFmpeg != nil && h.FFmpeg.BlackFrameRate > 0
		if timedVideo {
			// Keep the cloned IVF input on the same clock as the visible
			// intervals, even if replacing a camera resets its RTP clock.
			f.packet.Timestamp = uint32(f.At.Sub(s.Start) * 90000 / time.Second)
		}
		before := writer.Len()
		if writer.Add(f.At, f.packet) != nil {
			h.drop()
		} else if f.cameraOff || timedVideo && writer.Len() > before {
			s.observeCamera(f.At, f.cameraOff)
		}
	}
	h.EndedAt = time.Now().UTC()
	for _, s := range active {
		h.flush(s)
	}
	h.uploads.Wait()
	if h.dropped.Load() {
		h.failed(nil, "capture", "capture-gap", "")
	}
	slices.SortFunc(h.Parts, func(a, b segment) int { return a.Start.Compare(b.Start) })
	h.Gaps = h.gaps.Load()
	h.State = "sealed"
	if h.Gaps > 0 {
		h.State = "partial"
	}
	data, _ := json.Marshal(h.history)
	key := "/" + h.RoomID + "/" + h.SessionID + "/history.json"
	// Finalization runs outside the room lock and shares the upload limit.
	done := make(chan struct{})
	h.jobs <- func() {
		defer close(done)
		if !h.put(key, h.storedBytes(key, data)) {
			h.failed(nil, "history", "write-failed", key)
			log.Print("recording history upload failed")
		}
	}
	<-done
}

func (h *capture) flush(s *segment) {
	size := int64(s.Bytes)
	h.uploads.Add(1)
	job := func() {
		defer h.uploads.Done()
		defer h.buffered.Add(-size)
		tracks := make([]track, 0, len(s.Tracks))
		for _, t := range s.Tracks {
			if h.FFmpeg != nil && t.Container == "ogg" && t.writer.PadOpus(s.End.Sub(s.Start)) != nil {
				h.gaps.Add(1)
				h.failed(s, "capture", "capture-gap", "")
				continue
			}
			t.data = t.writer.Finish()
			t.writer = nil
			if len(t.data) == 0 {
				h.failed(s, "capture", "empty-track", "")
				h.gaps.Add(1)
				continue
			}
			tracks = append(tracks, t)
		}
		s.Tracks = tracks
		if len(tracks) == 0 {
			return
		}
		if h.FFmpeg != nil {
			data, err := h.FFmpeg.run(h.ctx, s)
			s.visible = nil
			if err != nil || len(data) == 0 {
				h.gaps.Add(1)
				h.failed(s, "transcode", "encode-failed", "")
				log.Print("recording transcode failed")
				return
			}
			s.Output = h.FFmpeg
			h.save(*s, "media", h.FFmpeg.Container, data)
			return
		}
		for _, t := range tracks {
			part := *s
			part.Start = t.Start
			part.Tracks = []track{t}
			kind := "audio"
			if t.Codec == h.Video.Codec {
				kind = "video"
			}
			h.save(part, kind, t.Container, t.data)
		}
	}
	// All publishers can leave at once. Once the packet queue is drained,
	// wait for worker capacity instead of discarding the last parts.
	if !h.EndedAt.IsZero() {
		h.jobs <- job
		return
	}
	select {
	case h.jobs <- job:
	default:
		h.uploads.Done()
		h.buffered.Add(-size)
		h.failed(s, "capture", "queue-full", "")
		h.gaps.Add(1)
	}
}

func (h *capture) save(s segment, kind, container string, data []byte) {
	id := string(s.Player)
	if !objectstore.Valid(id) || strings.Contains(id, "/") {
		h.failed(nil, "capture", "invalid-path", "")
		h.gaps.Add(1)
		return
	}
	s.Key = h.key(h.RoomID, h.SessionID, id, id, kind, container, s.Start)
	stored := h.storedBytes(s.Key, data)
	if !h.put(s.Key, stored) {
		h.failed(&s, "upload", "write-failed", s.Key)
		h.gaps.Add(1)
		return
	}
	s.Bytes = len(stored)
	s.SHA256 = sha256.Sum256(stored)
	for i := range s.Tracks {
		s.Tracks[i].data = nil
	}
	h.mu.Lock()
	h.Parts = append(h.Parts, s)
	h.mu.Unlock()
	h.ready(s, kind, container)
}

// Transform once so every retry and the manifest checksum use identical bytes.
func (h *capture) storedBytes(key string, data []byte) []byte {
	if h.encrypted {
		return h.envelope.Seal(key, data)
	}
	return data
}

func (h *capture) put(key string, data []byte) bool {
	for attempt := 0; ; attempt++ {
		ctx, cancel := context.WithTimeout(h.ctx, 30*time.Second)
		err := h.Store.Put(ctx, key, data)
		cancel()
		if err == nil {
			return true
		}
		if errors.Is(err, fs.ErrExist) || attempt == 2 {
			return false
		}
		select {
		case <-h.ctx.Done():
			return false
		case <-time.After(jitter.N(time.Second << attempt)):
		}
	}
}
