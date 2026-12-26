package gcpubsub

import (
	"context"
	"errors"
	"testing"
	"time"

	pb "cloud.google.com/go/pubsub/v2/apiv1/pubsubpb"
	"cloud.google.com/go/pubsub/v2/pstest"
)

func TestOrderedRedelivery(t *testing.T) {
	srv := pstest.NewServer()
	defer srv.Close()
	t.Setenv("PUBSUB_EMULATOR_HOST", srv.Addr)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()

	if _, err := Open(ctx, "", ""); err == nil {
		t.Fatal("missing project accepted")
	}
	const project = "queue-tests"
	const id = "session-commands"
	out, err := Open(ctx, project, "", id)
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	in, err := Open(ctx, project, id)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	if in.Ping(ctx) == nil || out.Ping(ctx) == nil {
		t.Fatal("missing resources reported healthy")
	}
	if out.Consume(ctx, nil) == nil || out.Publish(ctx, "unconfigured", "key", nil) == nil {
		t.Fatal("wrong role accepted")
	}

	topic, err := out.client.TopicAdminClient.CreateTopic(ctx, &pb.Topic{Name: "projects/" + project + "/topics/" + id})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{id, "wrong"} {
		_, err = in.client.SubscriptionAdminClient.CreateSubscription(ctx, &pb.Subscription{
			Name: "projects/" + project + "/subscriptions/" + name, Topic: topic.Name, EnableMessageOrdering: name == id,
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	other, err := Open(ctx, project, "wrong")
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if other.Ping(ctx) == nil || other.Consume(ctx, nil) == nil {
		t.Fatal("mismatched subscription accepted")
	}
	if err = in.Ping(ctx); err != nil {
		t.Fatal(err)
	}
	if err = out.Ping(ctx); err != nil {
		t.Fatal(err)
	}
	if err = out.Publish(ctx, id, "session-1", []byte("place")); err != nil {
		t.Fatal(err)
	}
	if got := srv.Messages()[0].OrderingKey; got != "session-1" {
		t.Fatal(got)
	}
	receive, stop := context.WithCancel(ctx)
	defer stop()
	attempts := 0
	err = in.Consume(receive, func(_ context.Context, b []byte) error {
		if string(b) != "place" {
			t.Errorf("unexpected payload %q", b)
		}
		attempts++
		if attempts == 1 {
			return errors.New("transient failure")
		}
		stop()
		return nil
	})
	if err != nil || attempts != 2 {
		t.Fatalf("deliveries=%d err=%v", attempts, err)
	}
	out.publishers[id].Stop()
	if out.Publish(ctx, id, "session-1", []byte("after stop")) == nil {
		t.Fatal("publish after stop succeeded")
	}
}
