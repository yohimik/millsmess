package socket

import (
	"context"
	"crypto/rand"
	"errors"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"testing"

	c "github.com/yohimik/millsmess/pkg/contracts"
)

func TestTypedTriggerPools(t *testing.T) {
	s, err := New(t.Context())
	check(t, err)
	defer s.HardStop()
	group := s.Room("shared")
	out1, out2 := &testWriter{}, &testWriter{}
	a, drop := subscribe(t, s, "a", "shared", out1)
	b, _ := subscribe(t, s, "b", "shared", out2)
	if !group.Join(a) || group.Join(a) || !group.Join(b) || group.Join(nil) || group.Leave(nil) ||
		s.ByID("b").Join(a) || s.ByUserID("other").Join(a) || s.Room("").Join(a) {
		t.Fatal("invalid membership")
	}
	if group != s.Room("shared") || group == s.ByUserID("shared") {
		t.Fatal("wrong room")
	}
	var order []string
	on := func(target Target, label string) func() {
		return target.OnPresenceChanged(func(_ context.Context, data c.PresenceChangedData) error {
			if data.PlayerID != "p" {
				t.Fatal(data)
			}
			order = append(order, label)
			return nil
		})
	}
	off := on(a, "socket")
	on(group, "group")
	on(s.ByUserID("shared"), "user")
	send := func(target Target) {
		check(t, target.TriggerPresenceChanged(t.Context(), c.PresenceChangedData{PlayerID: "p"}))
	}
	send(a)
	send(b)
	send(group)
	off()
	off()
	send(s.ByUserID("shared"))
	if !slices.Equal(order, []string{"socket", "group", "socket", "user"}) || out1.writes != 3 || out2.writes != 3 {
		t.Fatal(order, out1.writes, out2.writes)
	}
	// Callbacks may edit the same room without holding up its drain. Rejoining
	// creates a new membership that is absent from the in-flight snapshot.
	unsub := group.OnSocketDraining(func(ctx context.Context, data c.SocketDrainingData) error {
		if !group.Leave(b) || group.Leave(b) || !group.Join(b) {
			t.Fatal("reentrant leave/join")
		}
		return nil
	})
	check(t, group.TriggerSocketDraining(t.Context(), c.SocketDrainingData{Deadline: now()}))
	unsub()
	if out1.writes != 4 || out2.writes != 3 {
		t.Fatal("delivered stale membership")
	}
	drop()
	if group.Join(a) || group.Leave(a) {
		t.Fatal("closed connection retained")
	}
	send(group)
	if out1.writes != 4 || out2.writes != 4 {
		t.Fatal("disconnect affected wrong member")
	}
}

func TestAllGeneratedTriggerHandlers(t *testing.T) {
	s, err := New(t.Context())
	check(t, err)
	defer s.HardStop()
	sock, _ := subscribe(t, s, "a", "u", &testWriter{})
	var target Target = sock
	var names []string
	target.OnPlayerConnected(func(context.Context, c.PlayerConnectedData) error {
		names = append(names, c.MessageTypePlayerConnected)
		return nil
	})
	target.OnSocketDraining(func(context.Context, c.SocketDrainingData) error {
		names = append(names, c.MessageTypeSocketDraining)
		return nil
	})
	target.OnCredentialExpiring(func(context.Context, c.CredentialExpiringData) error {
		names = append(names, c.MessageTypeCredentialExpiring)
		return nil
	})
	target.OnRoomState(func(context.Context, c.RoomStateData) error {
		names = append(names, c.MessageTypeRoomState)
		return nil
	})
	target.OnRoomMemberChanged(func(context.Context, c.RoomMemberChangedData) error {
		names = append(names, c.MessageTypeRoomMemberChanged)
		return nil
	})
	target.OnPresenceChanged(func(context.Context, c.PresenceChangedData) error {
		names = append(names, c.MessageTypePresenceChanged)
		return nil
	})
	target.OnAttachRedirect(func(context.Context, c.AttachRedirectData) error {
		names = append(names, c.MessageTypeAttachRedirect)
		return nil
	})
	ctx := t.Context()
	check(t, target.TriggerPlayerConnected(ctx, c.PlayerConnectedData{}))
	check(t, target.TriggerSocketDraining(ctx, c.SocketDrainingData{}))
	check(t, target.TriggerCredentialExpiring(ctx, c.CredentialExpiringData{}))
	check(t, target.TriggerRoomState(ctx, c.RoomStateData{}))
	check(t, target.TriggerRoomMemberChanged(ctx, c.RoomMemberChangedData{}))
	check(t, target.TriggerPresenceChanged(ctx, c.PresenceChangedData{}))
	check(t, target.TriggerAttachRedirect(ctx, c.AttachRedirectData{}))
	if !slices.Equal(names, TriggerEvents()) {
		t.Fatal(names)
	}
	fail := errors.New("stop")
	for _, target := range []Target{sock, s.Room("custom")} {
		remove := target.OnPresenceChanged(func(context.Context, c.PresenceChangedData) error { return fail })
		if err := target.TriggerPresenceChanged(ctx, c.PresenceChangedData{}); !errors.Is(err, fail) {
			t.Fatal(err)
		}
		remove()
	}
}

type countWriter struct {
	Stream
	sent atomic.Int64
}

func (w *countWriter) Write(context.Context, uint16, []byte) error { w.sent.Add(1); return nil }

func TestConcurrentRoomRing(t *testing.T) {
	s, err := New(t.Context())
	check(t, err)
	defer s.HardStop()
	stable := &countWriter{}
	group := s.Room("race")
	anchor, _ := subscribe(t, s, "anchor", "fixed", stable)
	group.Join(anchor)
	const producers, turns = 32, 40
	var wg sync.WaitGroup
	start := make(chan struct{})
	for range producers {
		sock, _ := subscribe(t, s, c.ConnectionID(rand.Text()), c.PlayerID(rand.Text()), &countWriter{})
		wg.Go(func() {
			<-start
			for range turns {
				if s.Room("race") != group || !group.Join(sock) {
					t.Error("missing join")
					return
				}
				off := sock.OnSocketDraining(func(context.Context, c.SocketDrainingData) error { return nil })
				if err := group.TriggerSocketDraining(t.Context(), c.SocketDrainingData{}); err != nil {
					t.Error(err)
				}
				off()
				if !group.Leave(sock) {
					t.Error("missing leave")
					return
				}
			}
		})
	}
	close(start)
	runtime.GC()
	wg.Wait()
	if stable.sent.Load() != producers*turns || len(group.queue.run(snapshot, nil)) != 1 {
		t.Fatal("lost, duplicate or retained membership", stable.sent.Load())
	}
}

func TestEmptyRoomSubscription(t *testing.T) {
	s, err := New(t.Context())
	check(t, err)
	defer s.HardStop()
	calls := 0
	s.Room("waiting").OnSocketDraining(func(context.Context, c.SocketDrainingData) error { calls++; return nil })
	runtime.GC()
	runtime.GC()
	check(t, s.Room("waiting").TriggerSocketDraining(t.Context(), c.SocketDrainingData{}))
	if calls != 1 {
		t.Fatal("lost listener on an empty room")
	}
	off := s.Room("temporary").OnRoomState(func(context.Context, c.RoomStateData) error { return nil })
	off()
	off()
	d := s.rooms.(*roomDirectory)
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.listeners) != 1 {
		t.Fatal("listener retention")
	}
}
