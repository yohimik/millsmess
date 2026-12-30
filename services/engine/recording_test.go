package engine

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pion/rtp"
	"github.com/yohimik/millsmess/pkg/adapters/objectstore"
	"github.com/yohimik/millsmess/pkg/adapters/pion"
	contract "github.com/yohimik/millsmess/pkg/contracts"
	"github.com/yohimik/millsmess/pkg/server"
	"github.com/yohimik/millsmess/pkg/sessionengine"
)

func recordingFixture(t *testing.T) (Config, *rsa.PrivateKey) {
	t.Helper()
	dir := t.TempDir()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	check(t, err)
	der, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	check(t, err)
	path := filepath.Join(dir, "public.pem")
	check(t, os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}), 0600))
	cfg := Config{Recording: RecordingConfig{Enabled: true, Driver: "filesystem", Root: dir, WrapKey: path}}
	check(t, cfg.readRecording())
	return cfg, key
}

func TestRecordingConfig(t *testing.T) {
	cfg, _ := recordingFixture(t)
	s := server.New(t.Context())
	defer s.Close()
	cfg.RecordingFile = filepath.Join(t.TempDir(), "recording.json")
	if cfg.readRecording() == nil {
		t.Fatal("missing file")
	}
	for _, b := range []string{`{"unexpected":false}`, `{"audio":{"codec":"vp9"}}`, `{"video":{"container":"ogg"}}`} {
		check(t, os.WriteFile(cfg.RecordingFile, []byte(b), 0600))
		temp := cfg
		if temp.readRecording() == nil {
			t.Fatal(b)
		}
	}
	check(t, os.WriteFile(cfg.RecordingFile, []byte(`{"audio":{"codec":"pcmu","container":""},"video":{"codec":"vp9"}}`), 0600))
	check(t, cfg.readRecording())
	if cfg.Recording.Audio.Container != "mulaw" || cfg.Recording.Video.Codec != "vp9" {
		t.Fatal(cfg)
	}
	bad := filepath.Join(t.TempDir(), "bad")
	for _, change := range []func(*Config){
		func(c *Config) { c.Mode = "traceless"; c.Recording.Encryption = new(false) },
		func(c *Config) { c.Recording.Encryption = new(true); c.Recording.WrapKey = "" },
		func(c *Config) { c.Recording.EventTopic = "missing" },
		func(c *Config) { c.Recording.Workers = 17 },
		func(c *Config) { c.Recording.Path = "/../{startTime}.{container}" },
		func(c *Config) { c.Recording.Path = "/{bad}/{startTime}.{container}" },
		func(c *Config) { c.Recording.Path = "static.ogg" },
		func(c *Config) { c.Recording.WrapKey = bad },
		func(c *Config) { c.Recording.Driver = "unknown" },
		func(c *Config) { c.Recording.Driver = "gcs" },
		func(c *Config) { c.Recording.FFmpeg = &Transcode{Binary: "/absent/ffmpeg"} },
	} {
		c := cfg
		change(&c)
		if c.openRecording(t.Context(), s, &pool{}) == nil {
			t.Fatal("bad recording settings")
		}
	}
	for _, b := range []string{"bad key", "-----BEGIN PUBLIC KEY-----\nYQ==\n-----END PUBLIC KEY-----"} {
		check(t, os.WriteFile(bad, []byte(b), 0600))
		cfg.Recording.WrapKey = bad
		if _, err := cfg.Recording.validate(); err == nil {
			t.Fatal(b)
		}
	}
	c := RecordingConfig{Path: DefaultRecordingPath}
	if got := c.key("ROOM", "S", "User", "Player", "video", "ivf", time.Unix(0, 789)); got != "/ROOM/S/User/Player-789.ivf" {
		t.Fatal(got)
	}
}

type recordedMessages struct {
	calls [][]byte
	retry bool
}

func (m *recordedMessages) Publish(_ context.Context, topic, key string, data []byte) error {
	if topic != "recordings" || key != "session" {
		return errors.New("misrouted recording")
	}
	m.calls = append(m.calls, data)
	if m.retry && len(m.calls) == 1 {
		return errors.New("temporary")
	}
	return nil
}

func TestRecordingInstances(t *testing.T) {
	for _, name := range []string{"native", "custom", "transcode", "broken", "events", "plain", "plain-transcode"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			cfg, key := recordingFixture(t)
			c := &cfg.Recording
			cfg.Region = "us"
			plain := strings.HasPrefix(name, "plain")
			transcode := strings.HasSuffix(name, "transcode")
			if plain {
				cfg.RecordingFile = filepath.Join(c.Root, "direct.json")
				check(t, os.WriteFile(cfg.RecordingFile, []byte(`{"encryption":false}`), 0600))
				c.WrapKey = ""
				check(t, cfg.readRecording())
			}
			pub := &recordedMessages{retry: name == "native"}
			c.EventTopic, c.Publisher = "recordings", pub
			if transcode {
				c.Bucket = "test-bucket"
			}
			if name == "custom" {
				c.Path = "/archive/{kind}/{playerid}/{startTime}.{container}"
			}
			if transcode || name == "broken" {
				binary := "/bin/cat"
				if name == "broken" {
					binary = "false"
				}
				// A test executable accepts arbitrary FFmpeg arguments and copies stdin.
				if transcode {
					binary = filepath.Join(t.TempDir(), "pipe")
					check(t, os.WriteFile(binary, []byte("#!/bin/sh\ncat\n"), 0700))
				}
				c.FFmpeg = &Transcode{Binary: binary, Container: "mkv", AudioCodec: "copy", VideoCodec: "copy"}
			}
			s := server.New(t.Context())
			defer s.Close()
			p := newPool(testGame(), nil)
			check(t, cfg.openRecording(t.Context(), s, p))
			w := p.newWorker("worker", 1)
			check(t, w.Allocate("room", "session", 4))
			r := p.rooms["room"]
			p.startRecording(r)
			p.startRecording(r)
			if !p.occupied() {
				t.Fatal("pending recording ignored")
			}
			r.record("join", "user")
			peer := &peer{room: r, Player: "user", player: &participant{Camera: "current"}}
			pkt := &rtp.Packet{Header: rtp.Header{SSRC: 1}, Payload: []byte{0xf8, 0xff, 0xfe}}
			peer.recordPacket("stale", false, pkt)
			if name != "events" {
				peer.recordPacket("current", false, pkt)
				r.epoch++
				peer.recordPacket("current", false, pkt)
			}
			r.record("leave", "user")
			s.Close()
			open := func(path string) []byte {
				b, err := os.ReadFile(filepath.Join(c.Root, path))
				check(t, err)
				if plain {
					return b
				}
				data, err := objectstore.Open(key, path, b)
				check(t, err)
				return data
			}
			var h history
			check(t, json.Unmarshal(open("/room/session/history.json"), &h))
			if len(h.Events) != 2 || h.Events[0].Kind != "join" || h.Events[1].Kind != "leave" || h.SessionID != "session" {
				t.Fatal(h)
			}
			calls := pub.calls
			if pub.retry {
				if len(calls) != 3 || !bytes.Equal(calls[0], calls[1]) {
					t.Fatalf("retry count %d", len(calls))
				}
				calls = calls[1:]
			}
			if name == "events" && len(calls) != 0 || name != "events" && len(calls) != 2 {
				t.Fatalf("outcomes %d", len(calls))
			}
			seen := map[string]bool{}
			for _, b := range calls {
				if name == "broken" {
					var e contract.RecordingFailed
					check(t, json.Unmarshal(b, &e))
					if e.Type != "v1:recording.failed" || e.Data.Stage != "transcode" || e.Data.Reason != "encode-failed" || string(e.Data.RecordingID) != h.RecordingID || e.Data.PlayerID == nil || *e.Data.PlayerID != "user" {
						t.Fatal(e)
					}
					continue
				}
				var e contract.RecordingReady
				check(t, json.Unmarshal(b, &e))
				d := e.Data
				file, err := os.ReadFile(filepath.Join(c.Root, d.ObjectKey))
				check(t, err)
				if e.Type != "v1:recording.ready" || e.RegionID != "us" || e.Key != "session" || string(d.RecordingID) != h.RecordingID || d.Encrypted == nil || *d.Encrypted == plain || d.Transcoded != transcode || (d.Bucket != nil) != d.Transcoded || d.SizeBytes != count(int64(len(file))) || d.Sha256 != fmt.Sprintf("%x", sha256.Sum256(file)) || seen[d.ObjectKey] {
					t.Fatal(e)
				}
				seen[d.ObjectKey] = true
			}
			if name == "broken" {
				if h.Gaps != 2 || h.State != "partial" {
					t.Fatal(h)
				}
				return
			}
			if name == "events" {
				if len(h.Parts) != 0 || h.State != "sealed" {
					t.Fatal(h)
				}
				return
			}
			if len(h.Parts) != 2 || h.State != "sealed" {
				t.Fatal(h)
			}
			for i, part := range h.Parts {
				if part.Epoch != int64(i+1) || !bytes.HasPrefix(open(part.Key), []byte("OggS")) {
					t.Fatal(part)
				}
				b, _ := os.ReadFile(filepath.Join(c.Root, part.Key))
				if sha256.Sum256(b) != part.SHA256 {
					t.Fatal("checksum")
				}
				if name == "custom" && !strings.HasPrefix(part.Key, "/archive/audio/user/") {
					t.Fatal(part.Key)
				}
			}
		})
	}
}

type failedArchive struct {
	objectstore.Store
	err error
}

func (f failedArchive) Put(context.Context, string, []byte) error { return f.err }

func TestRecordingBackpressure(t *testing.T) {
	cfg, key := recordingFixture(t)
	a := cfg.Recording
	a.Store = failedArchive{err: fs.ErrExist}
	rec := newRecorder(a, &key.PublicKey)
	h := &capture{recorder: rec, packets: make(chan frame)}
	r := &room{capture: h, game: sessionengine.New(&privateGame{})}
	p := peer{room: r, player: &participant{Camera: "ok"}}
	packet := &rtp.Packet{Payload: []byte{42}}
	p.recordPacket("ok", false, packet)
	if h.gaps.Load() != 0 {
		t.Fatal("private packet queued")
	}
	r.game = testGame().NewRunner()
	p.recordPacket("ok", true, packet)
	h.Events = make([]event, 8192)
	r.record("leave", "a")
	h.flush(&segment{})
	if h.gaps.Load() != 3 {
		t.Fatal(h.gaps.Load())
	}
	if h.put("failed", nil) {
		t.Fatal("conflict")
	}
	rec.cancel()
	h.Store = failedArchive{err: errors.New("offline")}
	if h.put("failed", nil) {
		t.Fatal("offline")
	}
	h.envelope, _ = objectstore.NewEnvelope(&key.PublicKey)
	h.save(segment{Player: "invalid/name"}, "video", "ivf", nil)
	h.save(segment{Player: "valid"}, "video", "ivf", nil)
	if h.gaps.Load() != 5 {
		t.Fatal("unreported gaps")
	}
	close(rec.jobs)
	rec.workers.Wait()
}

func TestTranscodeValidation(t *testing.T) {
	a, _ := pion.Format{}.Resolve(false)
	v, _ := pion.Format{}.Resolve(true)
	for _, f := range []Transcode{
		{Binary: "false", Width: 1},
		{Binary: "false", Container: "unknown"},
		{Binary: "false", Container: "webm", VideoCodec: "bad"},
		{Binary: "false", Container: "mp4", VideoCodec: "libx264", AudioCodec: "bad"},
		{Binary: "false", Container: "webm", VideoCodec: "libx264", AudioCodec: "libopus"},
		{Binary: "false", Container: "mp4", VideoCodec: "copy", AudioCodec: "copy"},
	} {
		if f.validate(a, v) == nil {
			t.Fatal(f)
		}
	}
	f := Transcode{Binary: "false", Container: "mp4", VideoCodec: "libx264", AudioCodec: "aac", Width: 1280, Height: 720}
	check(t, f.validate(a, v))
	if _, err := f.run(t.Context(), []track{{Container: "h265"}, {Container: "ogg"}}); err == nil {
		t.Fatal("failure lost")
	}
}

func TestFFmpegMux(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("FFmpeg unavailable")
	}
	sample := func(src, codec, format string) []byte {
		b, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", src, "-t", "0.5", "-c", codec, "-f", format, "pipe:1").Output()
		check(t, err)
		return b
	}
	video := track{Container: "ivf", data: sample("color=blue:size=160x120:rate=15", "libvpx", "ivf")}
	audio := track{Container: "ogg", data: sample("anullsrc=r=48000:cl=stereo", "libopus", "ogg")}
	f := Transcode{Container: "mp4", VideoCodec: "libx264", AudioCodec: "aac", Width: 80, Height: 60}
	check(t, f.validate(pion.Format{}, pion.Format{}))
	for _, tracks := range [][]track{{video, audio}, {audio}, {video}} {
		data, err := f.run(t.Context(), tracks)
		check(t, err)
		cmd := exec.Command("ffmpeg", "-i", "pipe:0", "-f", "null", "-")
		cmd.Stdin = bytes.NewReader(data)
		report, err := cmd.CombinedOutput()
		if err != nil || len(tracks) == 2 && (!bytes.Contains(report, []byte("80x60")) || !bytes.Contains(report, []byte("Video: h264")) || !bytes.Contains(report, []byte("Audio: aac"))) {
			t.Fatalf("%s %v", report, err)
		}
	}
}

func TestRecordingDrainManyPublishers(t *testing.T) {
	cfg, key := recordingFixture(t)
	c := &cfg.Recording
	c.Workers, c.UploadQueue = 1, 1
	s := server.New(t.Context())
	defer s.Close()
	p := newPool(testGame(), nil)
	check(t, cfg.openRecording(t.Context(), s, p))
	w := p.newWorker("worker", 1)
	check(t, w.Allocate("r", "s", 0))
	r := p.rooms["r"]
	p.startRecording(r)
	h := r.capture
	for i := range 24 {
		peer := peer{room: r, Player: contract.PlayerID(string(rune('a' + i))), player: &participant{Camera: "cam"}}
		pkt := &rtp.Packet{Header: rtp.Header{SSRC: 1}, Payload: []byte{0xf8, 0xff, 0xfe}}
		peer.recordPacket("cam", false, pkt)
		pkt.Timestamp = 960
		peer.recordPacket("cam", false, pkt)
	}
	r.finishRecording()
	h.sessions.Wait()
	b, err := os.ReadFile(filepath.Join(c.Root, "r/s/history.json"))
	check(t, err)
	plain, err := objectstore.Open(key, "/r/s/history.json", b)
	check(t, err)
	var got history
	check(t, json.Unmarshal(plain, &got))
	if got.State != "sealed" || len(got.Parts) != 24 || h.buffered.Load() != 0 {
		t.Fatalf("state %s, %d parts", got.State, len(got.Parts))
	}
}

func TestRecordingLoss(t *testing.T) {
	cfg, key := recordingFixture(t)
	a := cfg.Recording
	a.Store = failedArchive{err: fs.ErrExist}
	a.Workers, a.UploadQueue = 1, 2
	rec := newRecorder(a, &key.PublicKey)
	defer rec.cancel()
	defer rec.workers.Wait()
	defer close(rec.jobs)
	h := &capture{recorder: rec, packets: make(chan frame, 1)}
	h.packets <- frame{event: event{Player: "source", At: time.Now()}, video: true, packet: &rtp.Packet{Payload: []byte{0x80}}}
	close(h.packets)
	h.run()
	if h.State != "partial" || h.Gaps == 0 {
		t.Fatal(h.history)
	}
	rec.buffered.Store(512 << 20)
	h = &capture{recorder: rec, packets: make(chan frame, 1)}
	h.packets <- frame{packet: &rtp.Packet{Payload: []byte{1}}}
	close(h.packets)
	h.run()
	if h.Gaps != 1 {
		t.Fatal(h.history)
	}
}

func (failedArchive) Close() error { return nil }

func TestRecordingWriteFailures(t *testing.T) {
	cfg, _ := recordingFixture(t)
	cfg.Region = "eu"
	pub := &recordedMessages{}
	cfg.Recording.EventTopic = "recordings"
	cfg.Recording.Publisher = pub
	cfg.Recording.Store = failedArchive{err: fs.ErrExist}
	s := server.New(t.Context())
	defer s.Close()
	p := newPool(testGame(), nil)
	check(t, cfg.openRecording(t.Context(), s, p))
	w := p.newWorker("worker", 1)
	check(t, w.Allocate("room", "session", 4))
	r := p.rooms["room"]
	p.startRecording(r)
	peer := &peer{room: r, Player: "user", player: &participant{Camera: "camera"}}
	peer.recordPacket("camera", false, &rtp.Packet{Header: rtp.Header{SSRC: 1}, Payload: []byte{0xf8, 0xff, 0xfe}})
	r.capture.drop()
	s.Close()
	stages := map[string]string{"upload": "write-failed", "capture": "capture-gap", "history": "write-failed"}
	for _, b := range pub.calls {
		var m contract.RecordingFailed
		check(t, json.Unmarshal(b, &m))
		if m.Type != contract.MessageTypeRecordingFailed || m.RegionID != "eu" || m.Data.Reason != stages[m.Data.Stage] ||
			(m.Data.ObjectKey == nil) != (m.Data.Stage == "capture") {
			t.Fatal(m)
		}
		delete(stages, m.Data.Stage)
	}
	if len(stages) != 0 {
		t.Fatalf("missing notifications: %v", stages)
	}
}

func TestRecordingPublisherLifecycle(t *testing.T) {
	t.Setenv("PUBSUB_EMULATOR_HOST", "localhost:12345")
	cfg, _ := recordingFixture(t)
	cfg.Region = "us"
	cfg.Backends.QueueConfig.Driver = "pubsub"
	cfg.Backends.QueueConfig.Project = "test-project"
	cfg.Recording.EventTopic = "events"
	s := server.New(t.Context())
	check(t, cfg.openRecording(t.Context(), s, &pool{}))
	s.Close()
}
