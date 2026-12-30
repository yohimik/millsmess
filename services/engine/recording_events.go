package engine

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"log"
	"strconv"
	"time"

	c "github.com/yohimik/millsmess/pkg/contracts"
	"github.com/yohimik/millsmess/pkg/server"
)

// The publisher drains after storage. A broker outage cannot occupy a capture
// or upload worker, and a delivery error never changes a saved file's status.
type outcomes struct {
	messages    *Messages
	region      c.RegionID
	producer    c.ProducerID
	incarnation c.Counter
	queue       chan c.RecordingTopicMessage
	done        chan struct{}
}

func (cfg Config) openOutcomes(ctx context.Context, s *server.Server, rec RecordingConfig) (*outcomes, error) {
	publisher := rec.Publisher
	if publisher == nil {
		q, err := cfg.Backends.QueueConfig.OpenPublisher(ctx, rec.EventTopic)
		if err != nil {
			return nil, err
		}
		s.OnClose(q.Close)
		publisher = q
	}
	messages, err := NewMessages(context.WithoutCancel(ctx))
	if err != nil {
		return nil, err
	}
	s.OnClose(func() { _ = messages.HardStop() })
	messages.Outbound.SubscribeRecordingTopic(func(ctx context.Context, m c.RecordingTopicMessage) error {
		var key c.QueueKey
		switch e := m.(type) {
		case *c.RecordingReady:
			key = e.Key
		case *c.RecordingFailed:
			key = e.Key
		}
		data, err := json.Marshal(m)
		if err != nil {
			return err
		}
		return publisher.Publish(ctx, rec.EventTopic, string(key), data)
	})
	events := &outcomes{
		messages:    messages,
		region:      c.RegionID(cfg.Region),
		producer:    c.ProducerID(cfg.Region + "-" + strconv.Itoa(max(1, cfg.Fleet.Node))),
		incarnation: count(time.Now().UnixNano()),
		queue:       make(chan c.RecordingTopicMessage, max(64, rec.UploadQueue*2)),
		done:        make(chan struct{}),
	}
	return events, nil
}

func (o *outcomes) drain(ctx context.Context) {
	defer close(o.done)
	for m := range o.queue {
		for attempt := 0; attempt < 3; attempt++ {
			timeout, cancel := context.WithTimeout(ctx, 5*time.Second)
			err := o.messages.PublishRecordingTopic(m, timeout)
			cancel()
			if err == nil {
				break
			}
			if attempt == 2 || ctx.Err() != nil {
				log.Print("recording notification failed")
				break
			}
			select {
			case <-ctx.Done():
			case <-time.After(time.Duration(attempt+1) * 100 * time.Millisecond):
			}
		}
	}
}

func (o *outcomes) send(m c.RecordingTopicMessage) {
	select {
	case o.queue <- m:
	default:
		log.Print("recording notification queue full")
	}
}

func (h *capture) ready(s segment, kind, container string) {
	o := h.events
	if o == nil {
		return
	}
	data := c.RecordingReadyData{
		RoomID:      c.RoomID(h.RoomID),
		SessionID:   c.SessionID(h.SessionID),
		RecordingID: c.RecordingID(h.RecordingID),
		PlayerID:    s.Player,
		StartedAt:   stamp(s.Start),
		Kind:        kind,
		Container:   container,
		Transcoded:  s.Output != nil,
		Encrypted:   &h.encrypted,
		ObjectKey:   s.Key,
		SizeBytes:   count(int64(s.Bytes)),
		Sha256:      hex.EncodeToString(s.SHA256[:]),
	}
	if h.Bucket != "" {
		data.Bucket = &h.Bucket
	}
	o.send(&c.RecordingReady{
		MessageID:           newMessageID(),
		Type:                c.MessageTypeRecordingReady,
		Version:             c.ProtocolVersion,
		OccurredAt:          now(),
		CorrelationID:       c.CorrelationID(h.RecordingID),
		RegionID:            o.region,
		ProducerID:          o.producer,
		ProducerIncarnation: o.incarnation,
		Key:                 c.QueueKey(h.SessionID),
		ExpiresAt:           stamp(time.Now().Add(24 * time.Hour)),
		Data:                data,
	})
}

func (h *capture) failed(s *segment, stage, reason, key string) {
	o := h.events
	if o == nil {
		return
	}
	data := c.RecordingFailedData{
		RoomID:      c.RoomID(h.RoomID),
		SessionID:   c.SessionID(h.SessionID),
		RecordingID: c.RecordingID(h.RecordingID),
		Stage:       stage,
		Reason:      reason,
	}
	if s != nil {
		player, start := s.Player, stamp(s.Start)
		data.PlayerID = &player
		data.StartedAt = &start
	}
	if key != "" {
		data.ObjectKey = &key
	}
	o.send(&c.RecordingFailed{
		MessageID:           newMessageID(),
		Type:                c.MessageTypeRecordingFailed,
		Version:             c.ProtocolVersion,
		OccurredAt:          now(),
		CorrelationID:       c.CorrelationID(h.RecordingID),
		RegionID:            o.region,
		ProducerID:          o.producer,
		ProducerIncarnation: o.incarnation,
		Key:                 c.QueueKey(h.SessionID),
		ExpiresAt:           stamp(time.Now().Add(24 * time.Hour)),
		Data:                data,
	})
}
