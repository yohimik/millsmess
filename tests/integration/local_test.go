//go:build mme_dev

package integration_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/coder/websocket"
	c "github.com/yohimik/millsmess/pkg/contracts"
	"github.com/yohimik/millsmess/services/engine"
	"github.com/yohimik/millsmess/services/socket"
)

func local(t *testing.T) http.Handler {
	t.Helper()
	app, err := engine.Local(t.Context(), testGame(), 2, true, engine.Config{}, socket.FromEnv())
	check(t, err)
	t.Cleanup(app.Close)
	return app
}

func TestGuestGame(t *testing.T) {
	for _, driver := range []string{"coder", "dgrr"} {
		t.Run(driver, func(t *testing.T) {
			t.Setenv("WS_DRIVER", driver)
			testGuestGame(t)
		})
	}
}

func testGuestGame(t *testing.T) {
	server := httptest.NewServer(local(t))
	defer server.Close()
	host := guest(t, server.URL)
	code := host.query(c.MessageTypeCreateRoom, object{"gameId": "counter", "regionId": "local", "idempotencyKey": id(), "settings": object{"visibility": "unlisted", "maxPlayers": 6, "maxSpectators": 0}})["roomId"]
	host.query(c.MessageTypeStartSession, object{"roomId": code, "idempotencyKey": id()})
	host.join(code)
	before := host.state("0", 1)
	other := guest(t, server.URL)
	other.join(code)
	other.state("0", 2)
	host.send(1, c.InputFrame{Lane: "unreliable-sequenced", Kind: c.MessageTypeInputFrame, Generation: "1", Sequence: "1", Tick: "1", Ack: c.Ack{AckSequence: "1"}, Data: c.InputFrameData{Entries: []c.InputEntry{{Payload: "A+gAyA=="}}}})
	after := host.state("1", 2)
	if after.Players[0].X <= before.Players[0].X || after.Node != before.Node {
		t.Fatal("movement missing")
	}
	host.command(0, c.MessageTypeDisconnect, object{})
	if s := other.state("0", 1); s.Players[0].ID != after.Players[1].ID {
		t.Fatal("wrong player left")
	}
	other.command(0, c.MessageTypeDisconnect, object{})
}

func TestRefuseInvalidClients(t *testing.T) {
	for _, driver := range []string{"coder", "dgrr"} {
		t.Run(driver, func(t *testing.T) {
			t.Setenv("WS_DRIVER", driver)
			testRefuseInvalidClients(t)
		})
	}
}

func testRefuseInvalidClients(t *testing.T) {
	s := httptest.NewServer(local(t))
	defer s.Close()
	response, err := http.Get(s.URL + "/ws")
	check(t, err)
	response.Body.Close()
	if response.StatusCode < 400 {
		t.Fatal("expected failed upgrade")
	}
	for _, attempt := range []func(client){
		func(p client) { p.command(0, c.MessageTypeConnect, object{"token": "bogus"}) },
		func(p client) { p.command(0, c.MessageTypeCreateRoom, object{}) },
		func(p client) { p.send(0, object{"type": "unknown"}) },
		func(p client) { p.send(1, object{"type": c.MessageTypeAttach}) },
		func(p client) { p.Write(p.ctx, websocket.MessageBinary, []byte{0, 0, '{'}) },
		func(p client) { p.Write(p.ctx, websocket.MessageText, []byte("hello")) },
	} {
		p := connect(t, s.URL, "mme.v1")
		attempt(p)
		if _, _, err := p.Read(p.ctx); err == nil || p.ctx.Err() != nil {
			t.Fatal("expected disconnect", err)
		}
	}
	for _, protocol := range []string{"unsupported", "mme.v1"} {
		req, err := http.NewRequest("GET", s.URL+"/ws", nil)
		check(t, err)
		req.Header.Set("Sec-WebSocket-Protocol", protocol)
		response, err := http.DefaultClient.Do(req)
		check(t, err)
		response.Body.Close()
		if response.StatusCode < 400 {
			t.Fatal("accepted invalid upgrade")
		}
	}
	_, response, err = websocket.Dial(t.Context(), "ws"+s.URL[4:]+"/ws", &websocket.DialOptions{Subprotocols: []string{"unsupported"}})
	if err == nil || response == nil || response.StatusCode != 400 {
		t.Fatal("expected version rejection", err)
	}
}

func TestIndependentGames(t *testing.T) {
	start := func(limit int) (string, func()) {
		app, err := engine.Local(t.Context(), testGame(), 1, false, engine.Config{MaxSessions: limit}, socket.Config{})
		check(t, err)
		srv := httptest.NewServer(app)
		return srv.URL, func() { srv.Close(); app.Close() }
	}
	first, stopFirst := start(1)
	second, stopSecond := start(2)
	defer stopSecond()
	create := func(p client) any {
		return p.query(c.MessageTypeCreateRoom, object{"gameId": "counter", "regionId": "local", "idempotencyKey": id(), "settings": object{"visibility": "unlisted", "maxPlayers": 2, "maxSpectators": 0}})["roomId"]
	}
	play := func(url string) client {
		p := guest(t, url)
		room := create(p)
		p.query(c.MessageTypeStartSession, object{"roomId": room, "idempotencyKey": id()})
		p.join(room)
		p.state("0", 1)
		return p
	}
	play(first)
	waiting := guest(t, first)
	code := create(waiting)
	waiting.command(0, c.MessageTypeStartSession, object{"roomId": code, "idempotencyKey": id()})
	var refusal struct {
		Data struct{ Error struct{ Code string } }
	}
	waiting.read(0, &refusal)
	if refusal.Data.Error.Code != "capacity-exhausted" {
		t.Fatal(refusal)
	}
	survivor := play(second)
	stopFirst()
	play(second)
	survivor.resync()
	survivor.state("0", 1)
}
