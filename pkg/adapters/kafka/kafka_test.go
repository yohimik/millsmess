package kafka

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kfake"
)

func TestRetryBeforeNextRecord(t *testing.T) {
	if bad, err := Open(nil, ""); err == nil {
		bad.Close()
		t.Fatal("accepted empty brokers")
	}
	const topic = "sessions"
	cluster, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.SeedTopics(1, topic))
	if err != nil {
		t.Fatal(err)
	}
	defer cluster.Close()
	q, err := Open(cluster.ListenAddrs(), topic)
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	defer cancel()
	for _, payload := range []string{"place", "join"} {
		if err = q.Publish(ctx, topic, "s1", []byte(payload)); err != nil {
			t.Fatal(err)
		}
	}
	calls := 0
	err = q.Consume(ctx, func(_ context.Context, data []byte) error {
		calls++
		switch calls {
		case 1:
			return errors.New("retry")
		case 2:
			if string(data) != "place" {
				t.Fatal("record skipped")
			}
			return nil
		default:
			if string(data) != "join" {
				t.Fatal("out of order")
			}
			cancel()
			return context.Canceled
		}
	})
	if !errors.Is(err, context.Canceled) || calls != 3 {
		t.Fatal(err, calls)
	}
}
