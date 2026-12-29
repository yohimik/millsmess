package client

import (
	"testing"
	"time"

	"github.com/yohimik/millsmess/pkg/session"
)

func TestDeltaGapAndRecovery(t *testing.T) {
	s := &Session{mode: UDP, compact: true, states: make(chan State, 1), links: map[Protocol]func([]byte) error{},
		probes: map[Protocol]probe{}, times: map[Protocol]time.Duration{}}
	requests := 0
	s.links[UDP] = func(packet []byte) error {
		// Network writes must not block other session operations.
		if !s.mu.TryLock() {
			t.Fatal("request sent with session locked")
		}
		s.mu.Unlock()
		if len(packet) != 1 || packet[0] != 255 {
			t.Fatal(packet)
		}
		requests++
		return nil
	}
	base := []byte{1, 2, 3, 4, 5, 6}
	next := []byte{1, 2, 3, 9, 5, 6}
	delta := session.Delta(base, next, 1)
	s.update(State{Tick: 1, Payload: session.Delta(nil, base, 0)})
	for tick := uint32(3); tick <= 8; tick++ {
		s.update(State{Tick: tick, Payload: delta})
	}
	s.probes[UDP] = probe{42, time.Now()}
	s.pong(UDP, 42, 8)
	if requests != 1 || s.latest != 1 {
		t.Fatal(requests, s.latest)
	}
	s.nextResync = time.Now().Add(-time.Second)
	s.update(State{Tick: 9, Payload: delta})
	if requests != 2 {
		t.Fatal("missing retry")
	}
	s.update(State{Tick: 10, Payload: session.Delta(nil, base, 0)})
	s.update(State{Tick: 11, Payload: delta})
	s.update(State{Tick: 9, Payload: delta})
	state := <-s.states
	if state.Tick != 11 || state.Payload[3] != 9 || requests != 2 {
		t.Fatal(state, requests)
	}
	s.update(State{Tick: 13, Payload: delta})
	if requests != 3 {
		t.Fatal("second gap did not request a fresh baseline")
	}
}
