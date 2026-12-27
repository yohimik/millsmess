package integration_test

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	c "github.com/yohimik/millsmess/pkg/contracts"
)

type object = map[string]any

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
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

func (p client) join(code any) string {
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
	return result["ticket"].(string)
}

func (p client) resync() {
	p.send(1, c.InputFrame{Lane: "unreliable-sequenced", Kind: "InputFrame", Generation: "1", Sequence: "1", Tick: "1", Ack: c.Ack{AckSequence: "1"}, Data: c.InputFrameData{Entries: []c.InputEntry{}, Resync: true}})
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
