package engine

import (
	"context"
	"encoding/base64"
	"github.com/yohimik/millsmess/pkg/adapters/native"
	c "github.com/yohimik/millsmess/pkg/contracts"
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
