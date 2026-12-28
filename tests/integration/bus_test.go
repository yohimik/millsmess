package integration_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"

	"github.com/yohimik/millsmess/pkg/bus"
	c "github.com/yohimik/millsmess/pkg/contracts"
	"github.com/yohimik/millsmess/services/engine"
	"github.com/yohimik/millsmess/services/inspector"
	"github.com/yohimik/millsmess/services/notary"
	"github.com/yohimik/millsmess/services/socket"
)

func read(t *testing.T, path string) []byte {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestAllCatalogHops(t *testing.T) {
	ctx := t.Context()
	s, err := socket.New(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	i, err := inspector.New(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer i.Stop()
	e, err := engine.New(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer e.Stop()
	n, err := notary.New(ctx, nil)
	check(t, err)
	defer n.Stop()
	receivers := map[string]*bus.Receiver{"Notary": n.Receiver, "Socket": s.Receiver, "Inspector": i.Receiver, "Engine": e.Receiver}
	var routes []struct {
		ID   string
		Hops [][3]string
	}
	if err := json.Unmarshal(read(t, "../../eventcatalog/generated/routes.json"), &routes); err != nil {
		t.Fatal(err)
	}
	for _, route := range routes {
		raw := read(t, "../../eventcatalog/contracts/examples/"+route.ID+".json")
		for _, hop := range route.Hops {
			r := receivers[hop[1]]
			if r == nil {
				continue
			}
			if r.Name() != hop[1] {
				t.Fatal(r.Name())
			}
			if err := r.Receive(ctx, hop[0], hop[2], raw); err != nil {
				t.Errorf("%s %v: %v", route.ID, hop, err)
			}
			if !errors.Is(r.Receive(ctx, "untrusted", hop[2], raw), bus.ErrRoute) {
				t.Fatal(route.ID)
			}
			if !errors.Is(r.Receive(ctx, hop[0], "unknown", raw), bus.ErrRoute) {
				t.Fatal(route.ID)
			}
		}
	}
	for _, raw := range []string{"{", `{"type":"v1:socket.connect","data":{"token":"hello","role":"admin"}}`, string(make([]byte, 256<<10+1))} {
		if s.Receive(ctx, "client", "Control", []byte(raw)) != bus.ErrPayload {
			t.Fatal("invalid data accepted")
		}
	}
}

func TestTypedSubscription(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	s, err := socket.NewMessages(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	count := 0
	registered := s.Connect.Subscribe(func(ctx context.Context, m *c.Connect) error {
		if m.Data.Token != "signed" {
			t.Fatal(m)
		}
		count++
		return nil
	})
	m := &c.Connect{Data: c.ConnectData{Token: "signed"}}
	if err := s.Connect.Publish(ctx, m); err != nil {
		t.Fatal(err)
	}
	if !registered || s.Connect.Subscribe(func(context.Context, *c.Connect) error { return nil }) {
		t.Fatal("registration did not freeze")
	}
	if err := s.Connect.Publish(ctx, m); err != nil || count != 2 {
		t.Fatal(err, count)
	}
	if s.Connect.Publish(ctx, nil) != bus.ErrPayload {
		t.Fatal("nil")
	}
	if _, err := s.Events().Trigger(ctx, c.MessageTypeConnect); err != bus.ErrPayload {
		t.Fatal(err)
	}
	route := bus.Route{From: "client", Channel: "Control", Message: c.MessageTypeConnect}
	if _, err := s.Events().Trigger(ctx, route); err != bus.ErrRoute {
		t.Fatal("wire route bypassed validation", err)
	}
	cancel()
	if s.Connect.Publish(ctx, m) != context.Canceled {
		t.Fatal("cancel")
	}
	s.Stop()
	if s.Connect.Publish(t.Context(), m) != context.Canceled {
		t.Fatal("stop")
	}
}

func TestCancelledLifecycle(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	s, err := socket.New(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	s.Stop()
	if err := s.Connect.Publish(t.Context(), &c.Connect{}); err != context.Canceled {
		t.Fatal(err)
	}
	cancel()
	if _, err := engine.New(ctx, nil); err != context.Canceled {
		t.Fatal(err)
	}
	if _, err := socket.New(ctx, nil); err != context.Canceled {
		t.Fatal(err)
	}
	if _, err := inspector.New(ctx, nil); err != context.Canceled {
		t.Fatal(err)
	}
}

func TestMissingReply(t *testing.T) {
	ctx := t.Context()
	s, err := notary.New(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	if _, err := s.VerifyToken.Call(ctx, &c.VerifyToken{}); err != bus.ErrReply {
		t.Fatal(err)
	}
	if _, err := s.IssueGuestToken.Call(ctx, &c.IssueGuestToken{}); err != bus.ErrReply {
		t.Fatal(err)
	}
	if notary.ReplyIssueGuestToken(ctx, c.GuestAccess{}) != bus.ErrReply || notary.ReplyVerifyToken(ctx, notary.Principal{}) != bus.ErrReply {
		t.Fatal("unbound reply")
	}
}
