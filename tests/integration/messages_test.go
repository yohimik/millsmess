package integration_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/yohimik/millsmess/pkg/bus"
	c "github.com/yohimik/millsmess/pkg/contracts"
	"github.com/yohimik/millsmess/services/engine"
	"github.com/yohimik/millsmess/services/inspector"
	"github.com/yohimik/millsmess/services/notary"
	"github.com/yohimik/millsmess/services/socket"
)

func TestServiceMessages(t *testing.T) {
	ctx := t.Context()
	source, err := engine.NewMessages(ctx)
	check(t, err)
	defer source.HardStop()
	sink, err := inspector.NewMessages(ctx)
	check(t, err)
	defer sink.HardStop()
	// In process, an adapter can forward the concrete value without a wire codec.
	linked := source.Outbound.SubscribePlacementReply(sink.PlacementReply.Publish)
	msg := &c.PlacementReply{Type: c.MessageTypePlacementReply, MessageID: c.MessageID(id())}
	refused := errors.New("refused")
	calls := 0
	listening := sink.SubscribePlacementReply(func(_ context.Context, got *c.PlacementReply) error {
		if got != msg {
			t.Fatal("wrong message")
		}
		calls++
		return refused
	})
	if err := source.PublishPlacementReply(ctx, msg); err != refused || calls != 1 {
		t.Fatal(err, calls)
	}
	if !linked || !listening || source.Outbound.SubscribePlacementReply(sink.PlacementReply.Publish) {
		t.Fatal("outbound registration did not freeze")
	}
	if err := source.PublishPlacementReply(ctx, nil); err != bus.ErrPayload {
		t.Fatal(err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if err := source.PublishPlacementReply(cancelled, msg); err != context.Canceled {
		t.Fatal(err)
	}
	source.HardStop()
	if err := source.PublishPlacementReply(ctx, msg); err != context.Canceled {
		t.Fatal(err)
	}
	if _, err := engine.NewMessages(cancelled); err == nil {
		t.Fatal("created a cancelled client")
	}
}

func TestBidirectionalMessagePools(t *testing.T) {
	ctx := t.Context()
	a, err := socket.NewMessages(ctx)
	check(t, err)
	defer a.HardStop()
	b, err := socket.NewMessages(ctx)
	check(t, err)
	defer b.HardStop()
	event := &c.MediaCandidates{Type: c.MessageTypeMediaCandidates}
	inbound, outbound := 0, 0
	a.SubscribeMediaCandidates(func(context.Context, *c.MediaCandidates) error { inbound++; return nil })
	a.Outbound.SubscribeMediaCandidates(func(context.Context, *c.MediaCandidates) error { outbound++; return nil })
	check(t, a.PublishMediaCandidates(ctx, event))
	check(t, b.PublishMediaCandidates(ctx, event))
	if inbound != 0 || outbound != 1 {
		t.Fatal(inbound, outbound)
	}
	check(t, a.MediaCandidates.Publish(ctx, event))
	if inbound != 1 || outbound != 1 {
		t.Fatal(inbound, outbound)
	}
}

// Exercise every generated signature against the independent catalog fixtures.
// Reflection is confined to this coverage test, so adding a route needs no test switch.
func TestAllServicePublishers(t *testing.T) {
	ctx := t.Context()
	s, err := socket.NewMessages(ctx)
	check(t, err)
	defer s.HardStop()
	i, err := inspector.NewMessages(ctx)
	check(t, err)
	defer i.HardStop()
	e, err := engine.NewMessages(ctx)
	check(t, err)
	defer e.HardStop()
	n, err := notary.NewMessages(ctx)
	check(t, err)
	defer n.HardStop()
	clients := map[string]reflect.Value{"Notary": reflect.ValueOf(n), "Socket": reflect.ValueOf(s), "Inspector": reflect.ValueOf(i), "Engine": reflect.ValueOf(e)}
	var routes []struct {
		ID, Kind, Delivery string
		Producers          []string
	}
	check(t, json.Unmarshal(read(t, "../../eventcatalog/generated/routes.json"), &routes))
	var deliveries []func()
	for _, route := range routes {
		if route.Kind != "events" && route.Delivery != "queue" {
			continue
		}
		for _, from := range route.Producers {
			client, ok := clients[from]
			if !ok {
				continue
			}
			publish := client.MethodByName("Publish" + route.ID)
			subscribe := client.Elem().FieldByName("Outbound").MethodByName("Subscribe" + route.ID)
			msg := reflect.New(publish.Type().In(1).Elem())
			if msg.Elem().Type().Name() != route.ID {
				t.Fatal(msg.Type())
			}
			check(t, json.Unmarshal(read(t, "../../eventcatalog/contracts/examples/"+route.ID+".json"), msg.Interface()))
			calls := 0
			handler := reflect.MakeFunc(subscribe.Type().In(0), func(args []reflect.Value) []reflect.Value {
				if args[1].Interface() != msg.Interface() {
					t.Fatal("message changed")
				}
				calls++
				return []reflect.Value{reflect.Zero(reflect.TypeFor[error]())}
			})
			if !subscribe.Call([]reflect.Value{handler})[0].Bool() {
				t.Fatal("frozen", route.ID)
			}
			deliveries = append(deliveries, func() {
				for range 2 {
					if err := publish.Call([]reflect.Value{reflect.ValueOf(ctx), msg})[0]; !err.IsNil() {
						t.Fatal(err.Interface())
					}
				}
				if calls != 2 {
					t.Fatal("unexpected subscription count", calls)
				}
			})
		}
	}
	for _, deliver := range deliveries {
		deliver()
	}
}
