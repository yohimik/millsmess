package engine

import (
	"context"
	"encoding/base64"
	"github.com/yohimik/millsmess/pkg/adapters/native"
	c "github.com/yohimik/millsmess/pkg/contracts"
	"github.com/yohimik/millsmess/pkg/session"
	"github.com/yohimik/millsmess/pkg/sessionengine"
	"testing"
)

func TestDirectPathLifetime(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	w := newPool(testGame(), nil).newWorker("node", 1)
	if err := w.listenGame(ctx, Config{NativeAddr: "invalid"}); err == nil {
		t.Fatal("invalid address")
	}
	p := &peer{room: &room{}, path: gamePath{mode: "udp"}}
	var ack c.AttachAckData
	w.paths.bind(ctx, p, &ack)
	if ack.NativeAddress != nil {
		t.Fatal("inactive listener")
	}
	if err := w.listenGame(ctx, Config{NativeAddr: "127.0.0.1:0", ICEIP: "192.0.2.1"}); err != nil {
		t.Fatal(err)
	}
	w.paths.bind(ctx, p, &ack)
	key, err := base64.StdEncoding.DecodeString(string(*ack.TransportKey))
	if err != nil {
		t.Fatal(err)
	}
	client := native.NewRecords(key, "udp", true)
	receive := w.paths.receive("udp")
	receive("first", nil, nil)
	receive("first", client.ID[:], nil)
	p.receiveGame(ctx, "udp", nil, nil)
	ping := make([]byte, 5)
	receive("first", client.Seal(ping), nil)
	p.room.game = &sessionengine.Runner{}
	sent := 0
	write := func(b []byte) bool { sent++; return len(client.Open(b)) == 9 }
	receive("second", client.Seal(ping), write)
	receive("first", client.Seal(ping), write)
	if sent != 1 {
		t.Fatal("wrong remote")
	}
	p.path.send = func([]byte) bool { return false }
	if !p.sendUpdate(ctx, nil, ping) {
		t.Fatal("failed packet disconnected seat")
	}
	cancel()
	receive("first", client.Seal(ping), write)
	p.closeGame()
	receive("first", client.Seal(ping), write)
	if sent != 1 {
		t.Fatal("accepted packet after revocation")
	}
}

func TestUnorderedCompactPath(t *testing.T) {
	ctx := t.Context()
	w := newPool(testGame(), nil).newWorker("node", 1)
	w.profile.SessionTransport = true
	w.profile.SimulationEncoding = "binary"
	sim := &counter{}
	r := &room{game: sessionengine.New(sim)}
	r.node.Store(w)
	p := &peer{room: r, attached: true, updates: make(chan []byte, 1), path: gamePath{mode: "webrtc-unordered", compact: true}}
	p.player = &participant{peer: p}
	r.players = []*participant{p.player}
	r.game.Join(p.player.member())
	w.paths.bind(ctx, p, &c.AttachAckData{})
	send := func([]byte) bool { return true }
	receive := func(packet ...byte) { p.receiveGame(ctx, p.path.mode, packet, send) }
	take := func() []byte {
		t.Helper()
		select {
		case b := <-p.updates:
			return b
		default:
			t.Fatal("no state")
			return nil
		}
	}
	receive(0, 0, 0, 0, 1)
	r.step(w)
	first := take()
	if first[0] != 3 || first[3] != 0 {
		t.Fatal(first)
	}
	receive(4, 3, 7)
	receive(4, 1, 1)
	receive(4, 3, 8)
	receive(4, 128)
	p.receiveGame(ctx, "webrtc-ordered", []byte{4, 5, 9}, send)
	r.step(w)
	next := take()
	if next[2] != 3 || sim.n != 7 || next[3] != 1 || len(next) > 8 {
		t.Fatal(next, sim.n)
	}
	if session.ApplyDelta(first[4:], next[3:], 1) == nil {
		t.Fatal("valid delta lost")
	}
	r.step(w)
	if len(p.updates) != 0 {
		t.Fatal("idle update")
	}
	receive(255)
	r.step(w)
	if take()[3] != 0 {
		t.Fatal("missing full recovery")
	}
}
