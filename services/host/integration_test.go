package host

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	c "github.com/staringfun/millsmess/pkg/contracts"
)

type object = map[string]any

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func testRuntime(t *testing.T) *runtime {
	t.Helper()
	a, err := testLocal(t.Context(), 2, true)
	check(t, err)
	t.Cleanup(a.close)
	return a
}

type client struct {
	t   *testing.T
	ctx context.Context
	*websocket.Conn
}

func connect(t *testing.T, url string, protocols ...string) client {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	t.Cleanup(cancel)
	conn, _, err := websocket.Dial(ctx, "ws"+url[4:]+"/ws", &websocket.DialOptions{Subprotocols: protocols})
	check(t, err)
	t.Cleanup(func() { conn.CloseNow() })
	return client{t, ctx, conn}
}

func (p client) send(stream uint16, value any) {
	p.t.Helper()
	b, err := json.Marshal(value)
	check(p.t, err)
	check(p.t, p.Write(p.ctx, websocket.MessageBinary, append(binary.BigEndian.AppendUint16(nil, stream), b...)))
}
func (p client) command(stream uint16, name string, data object) {
	p.t.Helper()
	p.send(stream, object{"type": name, "messageId": id(), "occurredAt": now(), "correlationId": id(), "version": c.ProtocolVersion, "data": data})
}
func (p client) read(stream uint16, v any) {
	p.t.Helper()
	typ, raw, err := p.Read(p.ctx)
	check(p.t, err)
	if typ != websocket.MessageBinary || len(raw) < 3 || binary.BigEndian.Uint16(raw) != stream {
		p.t.Fatal("bad frame")
	}
	check(p.t, json.Unmarshal(raw[2:], v))
}
func (p client) query(name string, data object) object {
	p.t.Helper()
	p.command(0, name, data)
	var reply struct {
		Type string
		Data struct {
			Result    object
			RequestID string
		}
	}
	p.read(0, &reply)
	if reply.Type != name || reply.Data.RequestID == "" || reply.Data.Result == nil {
		p.t.Fatal("failed", name, reply)
	}
	return reply.Data.Result
}
func guest(t *testing.T, url string) client {
	resp, err := http.Post(url+"/graphql", "application/json", strings.NewReader(`{"operationName":"IssueGuestToken","query":"mutation IssueGuestToken {issueGuestToken {token}}"}`))
	check(t, err)
	defer resp.Body.Close()
	var reply struct {
		Data struct{ IssueGuestToken struct{ Token string } }
	}
	check(t, json.NewDecoder(resp.Body).Decode(&reply))
	token := reply.Data.IssueGuestToken.Token
	if token == "" {
		t.Fatal("missing token")
	}
	p := connect(t, url, "mme.v1")
	p.command(0, "Connect", object{"token": token})
	return p
}
func (p client) join(code any) {
	result := p.query("JoinRoom", object{"roomId": code, "role": "player", "simulationEncodings": []string{"json"}, "idempotencyKey": id()})
	data := object{"protocol": 1, "supported": []int{1}, "schemaHash": hash, "clientBuild": "web", "simulationEncodings": []string{"json"}, "nextInputSequence": "1", "ticket": string(id())}
	p.command(1, "Attach", data)
	var refusal struct {
		Data struct{ Error struct{ Code string } }
	}
	p.read(1, &refusal)
	if refusal.Data.Error.Code != "forbidden" {
		p.t.Fatal(refusal)
	}
	data["ticket"] = result["ticket"]
	p.command(1, "Attach", data)
	var ack c.AttachAck
	p.read(1, &ack)
	if ack.Type != "AttachAck" || len(ack.Data.Roster) == 0 || ack.Data.TickRate != 30 {
		p.t.Fatal(ack)
	}
}
func (p client) state(ack c.Counter, n int) snapshot {
	for {
		var frame c.StateUpdate
		p.read(1, &frame)
		if frame.Kind != "StateUpdate" {
			p.t.Fatal(frame.Kind)
		}
		b, err := base64.StdEncoding.DecodeString(string(frame.Data.Payload))
		check(p.t, err)
		var s snapshot
		check(p.t, json.Unmarshal(b, &s))
		if frame.Ack.AckInputSequence == ack && len(s.Players) == n {
			return s
		}
	}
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
	a := testRuntime(t)
	server := httptest.NewServer(a.handler())
	defer server.Close()
	host := guest(t, server.URL)
	code := host.query("CreateRoom", object{"gameId": "counter", "regionId": "local", "idempotencyKey": id(), "settings": object{"visibility": "unlisted", "maxPlayers": 6, "maxSpectators": 0}})["roomId"]
	host.query("StartSession", object{"roomId": code, "idempotencyKey": id()})
	host.join(code)
	before := host.state("0", 1)
	other := guest(t, server.URL)
	other.join(code)
	other.state("0", 2)
	host.send(1, c.InputFrame{Lane: "unreliable-sequenced", Kind: "InputFrame", Generation: "1", Sequence: "1", Tick: "1", Ack: c.Ack{AckSequence: "1"}, Data: c.InputFrameData{Entries: []c.InputEntry{{Payload: "A+gAyA=="}}}})
	after := host.state("1", 2)
	if after.Players[0].X <= before.Players[0].X || after.Node != before.Node {
		t.Fatal("movement missing")
	}
	host.command(0, "Disconnect", object{})
	if s := other.state("0", 1); s.Players[0].ID != after.Players[1].ID {
		t.Fatal("wrong player left")
	}
	other.command(0, "Disconnect", object{})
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
	s := httptest.NewServer(testRuntime(t).handler())
	defer s.Close()
	response, err := http.Get(s.URL + "/ws")
	check(t, err)
	response.Body.Close()
	if response.StatusCode < 400 {
		t.Fatal("expected failed upgrade")
	}
	for _, attempt := range []func(client){
		func(p client) { p.command(0, "Connect", object{"token": "bogus"}) },
		func(p client) { p.command(0, "CreateRoom", object{}) },
		func(p client) { p.send(0, object{"type": "unknown"}) },
		func(p client) { p.send(1, object{"type": "Attach"}) },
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
