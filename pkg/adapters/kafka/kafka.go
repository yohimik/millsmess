// Package kafka implements the ordered Engine inbox with franz-go.
package kafka

import (
	"context"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
)

type Queue struct{ client *kgo.Client }

// Open binds a consumer group to one regional topic. A blank inbox is producer-only.
func Open(brokers []string, inbox string) (*Queue, error) {
	opts := []kgo.Opt{kgo.SeedBrokers(brokers...), kgo.AllowAutoTopicCreation()}
	if inbox != "" {
		opts = append(opts, kgo.ConsumeTopics(inbox), kgo.ConsumerGroup(inbox),
			kgo.ConsumeResetOffset(kgo.NewOffset().AtStart()), kgo.DisableAutoCommit(), kgo.BlockRebalanceOnPoll())
	}
	client, err := kgo.NewClient(opts...)
	if err != nil {
		return nil, err
	}
	return &Queue{client}, nil
}

func (q *Queue) Ping(ctx context.Context) error { return q.client.Ping(ctx) }
func (q *Queue) Close()                         { q.client.CloseAllowingRebalance() }
func (q *Queue) Publish(ctx context.Context, topic, key string, data []byte) error {
	return q.client.ProduceSync(ctx, &kgo.Record{Topic: topic, Key: []byte(key), Value: data}).FirstErr()
}

// Process in partition order. Never advance offsets past an unhandled record.
func (q *Queue) Consume(ctx context.Context, handle func(context.Context, []byte) error) error {
	for {
		batch := q.client.PollRecords(ctx, 64)
		if err := batch.Err(); err != nil {
			q.client.AllowRebalance()
			return err
		}
		records := batch.Records()
		for _, record := range records {
			for handle(ctx, record.Value) != nil {
				select {
				case <-ctx.Done():
					q.client.AllowRebalance()
					return ctx.Err()
				case <-time.After(100 * time.Millisecond):
				}
			}
		}
		err := q.client.CommitRecords(ctx, records...)
		q.client.AllowRebalance()
		if err != nil {
			return err
		}
	}
}
