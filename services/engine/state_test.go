package engine

import (
	"bytes"
	"context"
	"io"

	c "github.com/yohimik/millsmess/pkg/contracts"
	"github.com/yohimik/millsmess/pkg/ports"
	"testing"
	"time"
)

type stateSink struct {
	revision uint64
	reject   bool
	packets  chan []byte
}

func (s *stateSink) StateRevision() uint64 { return s.revision }
func (s *stateSink) SendState(msg []byte) bool {
	if s.reject {
		return false
	}
	s.packets <- msg
	return true
}
func TestPartialState(t *testing.T) {
	sink := &stateSink{packets: make(chan []byte, 8)}
	state := &stateStream{channel: sink}
	initial := []byte{1, 2, 3}
	state.send(initial)
	sink.revision = 1
	state.send(nil)
	state.send(make([]byte, 256))
	state.send(initial)
	for range 600 {
		state.send(initial)
	}
	state.send([]byte{1, 0, 3})
	sink.reject = true
	state.send([]byte{2, 0, 3})
	sink.reject = false
	state.send([]byte{2, 0, 4})
	sink.revision++
	state.send([]byte{2, 0, 4})
	close(sink.packets)
	for _, want := range [][]byte{{255, 1, 2, 3}, {1, 0}, {0, 2, 2, 4}, {255, 2, 0, 4}} {
		if got := <-sink.packets; !bytes.Equal(got, want) {
			t.Fatalf("got %v want %v", got, want)
		}
	}
	if len(sink.packets) != 0 {
		t.Fatal("redundant updates")
	}
}
func TestBinaryStep(t *testing.T) {
	w := newPool(testGame(), nil).newWorker("us-1", 1)
	w.profile.SimulationEncoding = ""
	if err := w.Allocate("room", "session", 2); err != nil {
		t.Fatal(err)
	}
	r := w.pool.rooms["room"]
	sink := &stateSink{revision: 1, packets: make(chan []byte, 2)}
	p := &peer{attached: true, room: r, outputState: newStateStream(t.Context(), sink)}
	defer p.outputState.stop()
	p.player = &participant{peer: p}
	r.players = []*participant{p.player}
	r.game.Join(p.player.member())
	r.step(w)
	select {
	case b := <-sink.packets:
		if b[0] != 255 {
			t.Fatal(b)
		}
	case <-time.After(time.Second):
		t.Fatal("missing snapshot")
	}
}

type statePublication struct {
	stateSink
	closes int
}

func (s *statePublication) Close() error { s.closes++; return nil }
func (s *statePublication) Subscribe(context.Context, string) (io.Closer, string, error) {
	return s, "answer", nil
}
func (s *statePublication) Publish(_ context.Context, _ string, receive func([]byte)) (ports.Publication, string, error) {
	if receive == nil {
		return nil, "", invalid
	}
	return s, "answer", nil
}

func TestStatePublicationReplacement(t *testing.T) {
	pub := &statePublication{}
	w := newPool(testGame(), pub).newWorker("us-1", 1)
	w.profile.SimulationEncoding = ""
	p := &peer{room: &room{}, player: &participant{}, ticket: "t"}
	ctx := context.WithValue(t.Context(), peerKey{}, p)
	desc := "{}"
	signal := &c.WebRTCSignal{Data: c.WebRTCSignalData{Action: "description", Ticket: &p.ticket, Description: &desc}}
	check(t, w.WebRTCSignal(ctx, signal))
	first := p.outputState
	check(t, w.WebRTCSignal(ctx, signal))
	if first == nil || p.outputState == first || pub.closes != 1 {
		t.Fatal("publisher replaced without a fresh state stream")
	}
	desc = `{"source":"off"}`
	check(t, w.WebRTCSignal(ctx, signal))
	if p.outputState != nil || pub.closes != 2 {
		t.Fatal("state stream still active")
	}
}
