package engine

import (
	"bytes"
	"context"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/yohimik/millsmess/pkg/adapters/objectstore"
	"github.com/yohimik/millsmess/pkg/adapters/pion"
	"github.com/yohimik/millsmess/pkg/ports"
	"github.com/yohimik/millsmess/pkg/server"
)

const DefaultRecordingPath = "/{roomid}/{sessionid}/{userid}/{playerid}-{startTime}.{container}"

// RecordingConfig belongs to one Engine. A supplied Store transfers ownership
// on successful startup. Only the public wrapping key belongs on Engine.
type RecordingConfig struct {
	Enabled bool
	// Encryption defaults to true. Only an explicit false permits raw objects.
	Encryption                                        *bool
	Publisher                                         ports.Publisher `json:"-"`
	Driver, Bucket, Root, WrapKey, EventTopic         string
	Store                                             objectstore.Store `json:"-"`
	Path                                              string
	Audio, Video                                      pion.Format
	FFmpeg                                            *Transcode
	PacketQueue, UploadQueue, Workers, SegmentSeconds int
}

func (cfg *Config) readRecording() error {
	if cfg.RecordingFile != "" {
		b, err := os.ReadFile(cfg.RecordingFile)
		if err != nil {
			return err
		}
		dec := json.NewDecoder(bytes.NewReader(b))
		dec.DisallowUnknownFields()
		if dec.Decode(&cfg.Recording) != nil || dec.Decode(new(any)) != io.EOF {
			return errors.New("invalid recording config")
		}
	}
	var err error
	cfg.Recording.Audio, err = cfg.Recording.Audio.Resolve(false)
	if err != nil {
		return err
	}
	cfg.Recording.Video, err = cfg.Recording.Video.Resolve(true)
	return err
}

func (c RecordingConfig) key(room, session, user, player, kind, container string, at time.Time) string {
	return strings.NewReplacer("{roomid}", room, "{sessionid}", session, "{userid}", user, "{playerid}", player,
		"{kind}", kind, "{container}", container, "{startTime}", strconv.FormatInt(at.UnixNano(), 10)).Replace(c.Path)
}

func (c RecordingConfig) encrypt() bool {
	return c.Encryption == nil || *c.Encryption
}

func (c *RecordingConfig) validate() (*rsa.PublicKey, error) {
	if c.Path != "" && !strings.HasPrefix(c.Path, "/") {
		c.Path = "/" + c.Path
	}
	if c.Path == "" {
		c.Path = DefaultRecordingPath
	}
	sample := c.key("room", "session", "user", "player", "audio", "ogg", time.Now())
	if !objectstore.Valid(sample) || !regexp.MustCompile(`^/?[a-zA-Z0-9._/-]+$`).MatchString(sample) ||
		!strings.Contains(c.Path, "{startTime}") || !strings.Contains(c.Path, "{container}") {
		return nil, errors.New("invalid recording path template")
	}
	if c.PacketQueue == 0 {
		c.PacketQueue = 1024
	}
	if c.UploadQueue == 0 {
		c.UploadQueue = 16
	}
	if c.Workers == 0 {
		c.Workers = 2
	}
	if c.SegmentSeconds == 0 {
		c.SegmentSeconds = 60
	}
	if c.PacketQueue < 1 || c.PacketQueue > 65536 || c.UploadQueue < 1 || c.UploadQueue > 256 || c.Workers < 1 || c.Workers > 16 || c.SegmentSeconds < 10 || c.SegmentSeconds > 600 {
		return nil, errors.New("invalid recording queue, worker or segment bounds")
	}
	if c.FFmpeg != nil {
		target := *c.FFmpeg
		if err := target.validate(c.Audio, c.Video); err != nil {
			return nil, err
		}
		c.FFmpeg = &target
	}
	if !c.encrypt() {
		return nil, nil
	}
	data, err := os.ReadFile(c.WrapKey)
	if err != nil {
		return nil, err
	}
	block, _ := pem.Decode(data)
	if block == nil {
		return nil, errors.New("missing recording public key")
	}
	pub, _ := x509.ParsePKIXPublicKey(block.Bytes)
	key, ok := pub.(*rsa.PublicKey)
	if !ok || key.N.BitLen() < 2048 {
		return nil, errors.New("expected RSA recording public key of at least 2048 bits")
	}
	return key, nil
}

func (cfg Config) openRecording(ctx context.Context, s *server.Server, p *pool) error {
	c := cfg.Recording
	if !c.Enabled {
		return nil
	}
	if cfg.Mode != "" && cfg.Mode != "standard" {
		return errors.New("recording.enabled requires standard mode")
	}
	key, err := c.validate()
	if err != nil {
		return err
	}
	if c.Store == nil {
		switch c.Driver {
		case "filesystem":
			c.Store, err = objectstore.Filesystem(c.Root)
		case "gcs":
			c.Store, err = objectstore.GoogleCloud(ctx, c.Bucket)
		default:
			return errors.New("unknown recording driver")
		}
		if err != nil {
			return err
		}
	}
	var events *outcomes
	if c.EventTopic != "" {
		events, err = cfg.openOutcomes(ctx, s, c)
		if err != nil {
			if cfg.Recording.Store == nil {
				c.Store.Close()
			}
			return err
		}
	}
	p.recorder = newRecorder(c, key)
	p.recorder.events = events
	if events != nil {
		go events.drain(p.recorder.ctx)
	}
	s.OnClose(p.stopRecording)
	return nil
}
