package integration_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/yohimik/millsmess/pkg/bus"
	c "github.com/yohimik/millsmess/pkg/contracts"
	"github.com/yohimik/millsmess/services/engine"
	"github.com/yohimik/millsmess/services/inspector"
	"github.com/yohimik/millsmess/services/notary"
	"github.com/yohimik/millsmess/services/socket"
)

func TestServiceQueueAPI(t *testing.T) {
	ctx := t.Context()
	i, err := inspector.NewDefault(ctx, nil)
	check(t, err)
	defer i.HardStop()
	e, err := engine.New(ctx)
	check(t, err)
	defer e.HardStop()
	s, err := socket.NewDefault(ctx, nil)
	check(t, err)
	defer s.HardStop()
	n, err := notary.New(ctx)
	check(t, err)
	defer n.HardStop()
	var received, commands, queries int
	const q = "us.engine.inbox"
	if !e.BindChannel(q, "EngineInbox") || e.BindChannel("invalid", "Missing") || !e.SubscribeEngineInbox(func(ctx context.Context, m c.EngineInboxMessage) error {
		received++
		return nil
	}) || !e.SubscribePlaceSession(func(ctx context.Context, m *c.PlaceSession) error {
		commands++
		return nil
	}) || !n.SubscribeVerifyToken(func(ctx context.Context, m *c.VerifyToken) error { queries++; return nil }) {
		t.Fatal("missing service binding")
	}
	// Forward through the real inbound decoder with a trusted queue and producer.
	if !i.Outbound.SubscribeEngineInbox(func(ctx context.Context, m c.EngineInboxMessage) error {
		raw, err := json.Marshal(m)
		if err != nil {
			return err
		}
		return e.Receive(ctx, "Inspector", q, raw)
	}) {
		t.Fatal("queue adapter")
	}
	check(t, e.Start())
	check(t, i.Start())
	check(t, n.Start())
	if e.BindChannel(q, "EngineInbox") || i.Outbound.SubscribeEngineInbox(func(context.Context, c.EngineInboxMessage) error { return nil }) {
		t.Fatal("late registration")
	}
	for id, msg := range map[string]c.EngineInboxMessage{
		"PlaceSession": &c.PlaceSession{}, "SyncRoomMember": &c.SyncRoomMember{}, "ClaimAssigned": &c.ClaimAssigned{}, "Drain": &c.Drain{},
	} {
		raw := read(t, "../../eventcatalog/contracts/examples/"+id+".json")
		check(t, json.Unmarshal(raw, msg))
		if e.Receive(ctx, "Inspector", "EngineInbox", raw) != bus.ErrRoute || e.Receive(ctx, "Socket", q, raw) != bus.ErrRoute {
			t.Fatal("unbound route", id)
		}
		check(t, i.PublishEngineInbox(msg, ctx))
	}
	check(t, n.VerifyToken.Publish(ctx, &c.VerifyToken{}))
	if queries != 1 || received != 4 || commands != 1 {
		t.Fatal(queries, received, commands)
	}
	if i.PublishEngineInbox(nil, ctx) != bus.ErrPayload || i.PublishEngineInbox((*c.Drain)(nil), ctx) != bus.ErrPayload || i.PublishEngineInbox(&c.MigrationClaimed{}, ctx) != bus.ErrRoute {
		t.Fatal("producer check")
	}
	if !s.SubscribeSocketTopic(func(context.Context, c.SocketTopicMessage) error { return nil }) {
		t.Fatal("socket queue")
	}
	check(t, s.Start())
	check(t, i.PublishSocketTopic(&c.DeliverProjection{}, ctx))
	check(t, i.PublishFleet(&c.CapacityAvailable{}, ctx))
	check(t, e.PublishEngineInbox(&c.MigrationClaimed{}, ctx))
	check(t, e.PublishInspectorWork(&c.PlacementReply{}, ctx))
	check(t, e.PublishInspectorWork(&c.SessionMoved{}, ctx))
	check(t, e.PublishFleet(&c.SessionPressure{}, ctx))
}

func TestEmptyServices(t *testing.T) {
	ctx := t.Context()
	i, err := inspector.New(ctx)
	check(t, err)
	e, err := engine.New(ctx)
	check(t, err)
	n, err := notary.New(ctx)
	check(t, err)
	s, err := socket.New(ctx)
	check(t, err)
	for r, channel := range map[*bus.Receiver]string{i.Receiver: "Placement", e.Receiver: "EngineInbox", n.Receiver: "GraphQL", s.Receiver: "Control"} {
		defer r.HardStop()
		if err := r.Receive(ctx, "client", channel, nil); err != bus.ErrRoute {
			t.Fatal(r.Name(), err)
		}
		if !r.BeforeStart(func(ctx context.Context) (context.Context, error) { return ctx, nil }) {
			t.Fatal("queue froze lifecycle")
		}
	}
}

func TestQueueForwarding(t *testing.T) {
	ctx := t.Context()
	e, err := engine.NewDefault(ctx, nil)
	check(t, err)
	defer e.HardStop()
	i, err := inspector.NewDefault(ctx, nil)
	check(t, err)
	defer i.HardStop()
	s, err := socket.NewDefault(ctx, nil)
	check(t, err)
	defer s.HardStop()
	// Route each queue over its catalog channel, including fanout to two consumers.
	forward := func(ctx context.Context, from, channel string, message any, targets ...*bus.Receiver) error {
		raw, err := json.Marshal(message)
		if err != nil {
			return err
		}
		for _, target := range targets {
			if err := target.Receive(ctx, from, channel, raw); err != nil {
				return err
			}
		}
		return nil
	}
	counts := map[string]int{}
	i.SubscribeInspectorWork(func(context.Context, c.InspectorWorkMessage) error { counts["work"]++; return nil })
	e.SubscribeEngineInbox(func(context.Context, c.EngineInboxMessage) error { counts["inbox"]++; return nil })
	i.SubscribeFleet(func(context.Context, c.FleetMessage) error { counts["inspector"]++; return nil })
	e.SubscribeFleet(func(context.Context, c.FleetMessage) error { counts["engine"]++; return nil })
	s.SubscribeSocketTopic(func(context.Context, c.SocketTopicMessage) error { counts["socket"]++; return nil })
	e.Outbound.SubscribeInspectorWork(func(ctx context.Context, msg c.InspectorWorkMessage) error {
		return forward(ctx, "Engine", "InspectorWork", msg, i.Receiver)
	})
	e.Outbound.SubscribeEngineInbox(func(ctx context.Context, msg c.EngineInboxMessage) error {
		return forward(ctx, "Engine", "EngineInbox", msg, e.Receiver)
	})
	e.Outbound.SubscribeFleet(func(ctx context.Context, msg c.FleetMessage) error {
		return forward(ctx, "Engine", "Fleet", msg, e.Receiver, i.Receiver)
	})
	i.Outbound.SubscribeFleet(func(ctx context.Context, msg c.FleetMessage) error {
		return forward(ctx, "Inspector", "Fleet", msg, i.Receiver, e.Receiver)
	})
	i.Outbound.SubscribeSocketTopic(func(ctx context.Context, msg c.SocketTopicMessage) error {
		return forward(ctx, "Inspector", "SocketTopic", msg, s.Receiver)
	})
	check(t, i.Start())
	check(t, e.Start())
	check(t, s.Start())
	for name, msg := range map[string]any{
		"MigrationClaimed": &c.MigrationClaimed{}, "PlacementReply": &c.PlacementReply{}, "SessionMoved": &c.SessionMoved{},
		"SessionPressure": &c.SessionPressure{}, "CapacityAvailable": &c.CapacityAvailable{}, "DeliverProjection": &c.DeliverProjection{},
	} {
		check(t, json.Unmarshal(read(t, "../../eventcatalog/contracts/examples/"+name+".json"), msg))
		switch v := msg.(type) {
		case c.EngineInboxMessage:
			check(t, e.PublishEngineInbox(v, ctx))
		case c.InspectorWorkMessage:
			check(t, e.PublishInspectorWork(v, ctx))
		case *c.SessionPressure:
			check(t, e.PublishFleet(v, ctx))
		case *c.CapacityAvailable:
			check(t, i.PublishFleet(v, ctx))
		case c.SocketTopicMessage:
			check(t, i.PublishSocketTopic(v, ctx))
		}
	}
	if counts["inbox"] != 1 || counts["work"] != 2 || counts["inspector"] != 2 || counts["engine"] != 2 || counts["socket"] != 1 {
		t.Fatal(counts)
	}
	if e.PublishFleet(&c.CapacityAvailable{}, ctx) != bus.ErrRoute || i.PublishFleet(&c.SessionPressure{}, ctx) != bus.ErrRoute || e.PublishEngineInbox(&c.PlaceSession{}, ctx) != bus.ErrRoute {
		t.Fatal("cross-producer publish")
	}
	for _, err := range []error{e.PublishEngineInbox(nil, ctx), e.PublishFleet(nil, ctx), e.PublishInspectorWork(nil, ctx), i.PublishFleet(nil, ctx), i.PublishSocketTopic(nil, ctx)} {
		if err != bus.ErrPayload {
			t.Fatal(err)
		}
	}
}
