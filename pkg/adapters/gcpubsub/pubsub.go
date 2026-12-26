// Package gcpubsub uses pre-provisioned ordered topics and pull subscriptions.
// Authentication and PUBSUB_EMULATOR_HOST are handled by Google's client.
package gcpubsub

import (
	"context"
	"errors"
	"fmt"

	"cloud.google.com/go/pubsub/v2"
	pb "cloud.google.com/go/pubsub/v2/apiv1/pubsubpb"
)

type Queue struct {
	client       *pubsub.Client
	publishers   map[string]*pubsub.Publisher
	subscription *pubsub.Subscriber
}

// Open uses a subscription with the same ID as the Engine topic. Inspector
// supplies the set of writable topics and an empty subscription.
func Open(ctx context.Context, project, inbox string, topics ...string) (*Queue, error) {
	client, err := pubsub.NewClient(ctx, project)
	if err != nil {
		return nil, err
	}
	q := &Queue{client: client, publishers: make(map[string]*pubsub.Publisher)}
	for _, name := range topics {
		p := client.Publisher(name)
		p.EnableMessageOrdering = true
		q.publishers[name] = p
	}
	if inbox != "" {
		q.subscription = client.Subscriber(inbox)
	}
	return q, nil
}

func (q *Queue) Ping(ctx context.Context) error {
	if q.subscription != nil {
		sub, err := q.client.SubscriptionAdminClient.GetSubscription(ctx, &pb.GetSubscriptionRequest{Subscription: q.subscription.String()})
		if err != nil {
			return err
		}
		if !sub.EnableMessageOrdering || sub.Topic != "projects/"+q.client.Project()+"/topics/"+q.subscription.ID() {
			return errors.New("expected an ordered subscription for the matching Engine topic")
		}
	}
	for _, p := range q.publishers {
		if _, err := q.client.TopicAdminClient.GetTopic(ctx, &pb.GetTopicRequest{Topic: p.String()}); err != nil {
			return err
		}
	}
	return nil
}

func (q *Queue) Publish(ctx context.Context, topic, key string, data []byte) error {
	p, ok := q.publishers[topic]
	if !ok {
		return fmt.Errorf("unconfigured Pub/Sub topic %q", topic)
	}
	_, err := p.Publish(ctx, &pubsub.Message{Data: data, OrderingKey: key}).Get(ctx)
	if err != nil {
		p.ResumePublish(key)
	}
	return err
}

func (q *Queue) Consume(ctx context.Context, handle func(context.Context, []byte) error) error {
	if q.subscription == nil {
		return errors.New("missing Pub/Sub subscription")
	}
	// Fail before pulling from a misrouted or unordered subscription. A
	// readiness check alone can race the first delivery during startup.
	if err := q.Ping(ctx); err != nil {
		return err
	}
	return q.subscription.Receive(ctx, func(ctx context.Context, m *pubsub.Message) {
		if handle(ctx, m.Data) != nil {
			m.Nack()
			return
		}
		m.Ack()
	})
}

func (q *Queue) Close() {
	for _, p := range q.publishers {
		p.Stop()
	}
	q.client.Close()
}
