//go:build mme_dev

package integration_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gobwas/ws"
	"github.com/yohimik/millsmess/pkg/bus"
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

func TestRejectedSocketSkipsRoomMembership(t *testing.T) {
	cfg := socket.Config{Hooks: []socket.RegisterHooks{func(s *socket.Service) {
		s.OnClient(func(ctx context.Context, client bus.Client) (context.Context, error) { return ctx, context.Canceled })
		s.SubscribeConnect(func(context.Context, *c.Connect) error { t.Error("called application middleware"); return nil })
	}}, OnConnect: func(*socket.Service, *socket.Socket) { t.Error("joined rooms after rejection") }}
	app, err := engine.Local(t.Context(), testGame(), 1, false, engine.Config{}, cfg)
	check(t, err)
	defer app.Close()
	srv := httptest.NewServer(app)
	defer srv.Close()
	p := connect(t, srv.URL)
	p.command(0, c.MessageTypeConnect, object{"token": guestToken(t, srv.URL)})
	if _, _, err := p.Read(p.ctx); err == nil || p.ctx.Err() != nil {
		t.Fatal("expected disconnect", err)
	}
}

func TestRefuseInvalidClients(t *testing.T) {
	s := httptest.NewServer(local(t))
	defer s.Close()
	response, err := http.Get(s.URL + "/")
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
		func(p client) { p.write(ws.OpBinary, []byte{0, 0, '{'}) },
		func(p client) { p.write(ws.OpText, []byte("hello")) },
	} {
		p := connect(t, s.URL)
		attempt(p)
		if _, _, err := p.Read(p.ctx); err == nil || p.ctx.Err() != nil {
			t.Fatal("expected disconnect", err)
		}
	}
	for _, protocol := range []string{"unsupported", "mme.v1"} {
		req, err := http.NewRequest("GET", s.URL+"/", nil)
		check(t, err)
		req.Header.Set("Sec-WebSocket-Protocol", protocol)
		response, err := http.DefaultClient.Do(req)
		check(t, err)
		response.Body.Close()
		if response.StatusCode < 400 {
			t.Fatal("accepted invalid upgrade")
		}
	}
	_, _, _, err = (ws.Dialer{Protocols: []string{"unsupported"}}).Dial(t.Context(), "ws"+s.URL[4:]+"/")
	if err != ws.StatusError(http.StatusBadRequest) {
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

func TestSocketRooms(t *testing.T) {
	type admission struct {
		svc  *socket.Service
		sock *socket.Socket
	}
	accepted := make(chan admission, 4)
	cfg := socket.Config{OnConnect: func(s *socket.Service, sock *socket.Socket) {
		accepted <- admission{s, sock}
	}}
	app, err := engine.Local(t.Context(), testGame(), 2, true, engine.Config{}, cfg)
	check(t, err)
	defer app.Close()
	server := httptest.NewServer(app)
	defer server.Close()
	token := guestToken(t, server.URL)
	open := func(token string) client {
		p := connect(t, server.URL)
		p.command(0, c.MessageTypeConnect, object{"token": token})
		if token != "invalid" && p.connected().Region != "local" {
			t.Fatal("wrong region")
		}
		return p
	}
	ready := func(p client) admission {
		select {
		case a := <-accepted:
			return a
		case <-p.ctx.Done():
			t.Fatal("socket not registered")
			return admission{}
		}
	}
	a := open(token)
	first := ready(a)
	b := open(token)
	second := ready(b)
	if first.sock.ID() == second.sock.ID() || first.sock.UserID() != second.sock.UserID() || first.sock.UserID() == "" {
		t.Fatal("incorrect socket identity")
	}
	rejected := open("invalid")
	if _, _, err := rejected.Read(rejected.ctx); err == nil || rejected.ctx.Err() != nil {
		t.Fatal("expected admission refusal")
	}
	if len(accepted) != 0 {
		t.Fatal("unverified subscription")
	}

	notify := func(target socket.Target, deadline c.Timestamp) {
		check(t, target.Trigger(a.ctx, socket.SocketDraining(c.SocketDrainingData{Deadline: deadline})))
	}
	expect := func(p client, deadline string) {
		t.Helper()
		stream, name, fields := p.packet()
		if stream != 0 || name != c.MessageTypeSocketDraining || fields["deadline"] != deadline {
			t.Fatal(stream, name, fields)
		}
	}
	user := first.svc.ByUserID(first.sock.UserID())
	notify(first.sock, "2027-01-01T00:00:01.000Z")
	notify(first.svc.ByID(second.sock.ID()), "2027-01-01T00:00:02.000Z")
	notify(user, "2027-01-01T00:00:03.000Z")
	expect(a, "2027-01-01T00:00:01.000Z")
	expect(b, "2027-01-01T00:00:02.000Z")
	expect(a, "2027-01-01T00:00:03.000Z")
	expect(b, "2027-01-01T00:00:03.000Z")
	a.command(0, c.MessageTypeDisconnect, object{})
	select {
	case <-first.sock.Done():
	case <-a.ctx.Done():
		t.Fatal("explicit disconnect did not leave")
	}
	notify(user, "2027-01-01T00:00:04.000Z")
	expect(b, "2027-01-01T00:00:04.000Z")
	b.conn.Close()
	select {
	case <-second.sock.Done():
	case <-b.ctx.Done():
		t.Fatal("transport loss did not leave")
	}
	notify(user, "2027-01-01T00:00:05.000Z")
}
