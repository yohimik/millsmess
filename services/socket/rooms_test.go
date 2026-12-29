package socket

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	c "github.com/yohimik/millsmess/pkg/contracts"
	"github.com/yohimik/millsmess/pkg/ports"
)

type testWriter struct {
	Stream
	writes int
	err    error
}

func (w *testWriter) Write(ctx context.Context, stream uint16, wire []byte) error {
	w.writes++
	return w.err
}

func subscribe(t *testing.T, s *Service, id c.ConnectionID, player c.PlayerID, conn Stream) (*Socket, func()) {
	t.Helper()
	p := &peer{connection: id, Principal: ports.Principal{Player: player, Expiry: time.Now().Add(time.Minute)}}
	sock, leave := s.bind(s.Context(), conn, p)
	t.Cleanup(leave)
	return sock, leave
}

func TestRoomIsolation(t *testing.T) {
	ctx := t.Context()
	s, err := New(ctx)
	check(t, err)
	defer s.HardStop()
	other, err := New(ctx)
	check(t, err)
	defer other.HardStop()
	event := SocketDraining(c.SocketDrainingData{Deadline: now()})
	user := s.ByUserID("shared")
	first := &testWriter{err: errors.New("write failed")}
	second, distinct, remote := &testWriter{}, &testWriter{}, &testWriter{}
	sock, leave := subscribe(t, s, "1", "shared", first)
	subscribe(t, s, "2", "shared", second)
	subscribe(t, s, "shared", "other", distinct)
	subscribe(t, other, "3", "shared", remote)
	if err := user.Trigger(ctx, event); !errors.Is(err, first.err) || first.writes != 1 || second.writes != 1 || distinct.writes != 0 || remote.writes != 0 {
		t.Fatal("delivery did not isolate audiences or stopped at a failed write", err)
	}
	check(t, s.ByID("shared").Trigger(ctx, event))
	if distinct.writes != 1 || second.writes != 1 {
		t.Fatal("connection and player keys collided")
	}
	leave()
	check(t, s.ByID(sock.ID()).Trigger(ctx, event))
	check(t, user.Trigger(ctx, event))
	if err := sock.Trigger(ctx, event); err != context.Canceled || first.writes != 1 || second.writes != 2 {
		t.Fatal("stale socket or missing sibling", err)
	}
	s.HardStop()
	if err := user.Trigger(ctx, event); err != context.Canceled {
		t.Fatal("stopped service", err)
	}
}

func TestTargetContracts(t *testing.T) {
	ctx := t.Context()
	s, err := New(ctx)
	check(t, err)
	defer s.HardStop()
	out := &testWriter{}
	sock, _ := subscribe(t, s, "conn", "player", out)
	user := s.ByUserID(sock.UserID())
	expiring := CredentialExpiring(c.CredentialExpiringData{ExpiresAt: now()})
	for _, event := range []Event{expiring, AttachRedirect(c.AttachRedirectData{})} {
		if user.Trigger(ctx, event) != denied {
			t.Fatal("private event allowed on user room")
		}
		check(t, s.ByID(sock.ID()).Trigger(ctx, event))
	}
	if s.ByID("").Trigger(ctx, expiring) != invalid {
		t.Fatal("empty selector")
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	for _, target := range []Target{sock, s.ByID(sock.ID())} {
		if target.Trigger(cancelled, expiring) != context.Canceled {
			t.Fatal("cancelled trigger")
		}
		if target.Trigger(ctx, AttachRedirect(c.AttachRedirectData{Ticket: strings.Repeat("x", 65536)})) != invalid {
			t.Fatal("oversized event")
		}
		for _, event := range []Event{RoomState(c.RoomStateData{}), RoomMemberChanged(c.RoomMemberChangedData{}), PresenceChanged(c.PresenceChangedData{})} {
			check(t, target.Trigger(ctx, event))
		}
	}
	if out.writes != 8 {
		t.Fatal(out.writes)
	}
}

type blockedWriter struct {
	Stream
	started chan struct{}
}

func (w *blockedWriter) Write(ctx context.Context, _ uint16, _ []byte) error {
	close(w.started)
	<-ctx.Done()
	return ctx.Err()
}

func TestDisconnectDuringRoomTrigger(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	s, err := New(ctx)
	check(t, err)
	defer s.HardStop()
	blocked := &blockedWriter{started: make(chan struct{})}
	_, leave := subscribe(t, s, "first", "player", blocked)
	stale, replacement := &testWriter{}, &testWriter{}
	_, drop := subscribe(t, s, "second", "player", stale)
	user := s.ByUserID("player")
	event := SocketDraining(c.SocketDrainingData{Deadline: now()})
	done := make(chan error, 1)
	go func() { done <- user.Trigger(ctx, event) }()
	select {
	case <-blocked.started:
	case <-ctx.Done():
		t.Fatal("write did not start")
	}
	drop()
	subscribe(t, s, "next", "player", replacement)
	leave()
	if err := <-done; !errors.Is(err, context.Canceled) || stale.writes != 0 || replacement.writes != 0 {
		t.Fatal("snapshot delivered to departed or newly joined socket", err)
	}
	check(t, user.Trigger(ctx, event))
	if replacement.writes != 1 {
		t.Fatal("replacement missed next trigger")
	}
}

func TestPrivateRevocationScope(t *testing.T) {
	s, err := NewDefault(t.Context(), &proxy{})
	check(t, err)
	defer s.HardStop()
	calls := 0
	target := eviction{"conn", "2", func() { calls++ }}
	raw, _ := json.Marshal(c.ConnectionSuperseded{MessageID: newMessageID(), Type: c.MessageTypeConnectionSuperseded, Version: c.ProtocolVersion, OccurredAt: now(), CorrelationID: c.CorrelationID(rand.Text()), Data: c.ConnectionSupersededData{ConnectionID: "conn", Generation: "1"}})
	ctx := context.WithValue(t.Context(), evictionKey{}, target)
	check(t, s.Receive(ctx, "Notary", "PlayerDisconnects", raw))
	if calls != 0 {
		t.Fatal("old generation closed replacement")
	}
	events := make(chan []byte)
	close(events)
	g := gateway{service: s}
	g.watch(t.Context(), events, target)
	if calls != 1 {
		t.Fatal("authority loss left socket active")
	}
}
