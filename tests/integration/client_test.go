package integration_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"maps"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gobwas/ws"
	"github.com/gobwas/ws/wsutil"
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
	t    *testing.T
	ctx  context.Context
	conn net.Conn
	rw   io.ReadWriter
}

func connect(t *testing.T, url string) client {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	t.Cleanup(cancel)
	conn, reader, handshake, err := (ws.Dialer{Protocols: []string{"mme.v1"}}).Dial(ctx, "ws"+url[4:])
	check(t, err)
	t.Cleanup(func() { conn.Close() })
	if handshake.Protocol != "mme.v1" {
		t.Fatal("unexpected socket protocol", handshake.Protocol)
	}
	deadline, _ := ctx.Deadline()
	check(t, conn.SetDeadline(deadline))
	var rw io.ReadWriter = conn
	if reader != nil {
		// The handshake may have read the first frame along with the HTTP headers.
		rw = struct {
			io.Reader
			io.Writer
		}{reader, conn}
	}
	return client{t, ctx, conn, rw}
}

func (p client) Read(ctx context.Context) (ws.OpCode, []byte, error) {
	stop := context.AfterFunc(ctx, func() { p.conn.Close() })
	defer stop()
	data, op, err := wsutil.ReadServerData(p.rw)
	return op, data, err
}

func (p client) write(op ws.OpCode, raw []byte) {
	p.t.Helper()
	check(p.t, wsutil.WriteClientMessage(p.conn, op, raw))
}

func (p client) send(stream uint16, value any) {
	p.t.Helper()
	raw, err := json.Marshal(value)
	check(p.t, err)
	var frame object
	check(p.t, json.Unmarshal(raw, &frame))
	kind, _ := frame["kind"].(string)
	delete(frame, "kind")
	if data, ok := frame["data"].(object); ok {
		delete(frame, "data")
		maps.Copy(frame, data)
	}
	p.command(stream, kind, frame)
}

func (p client) command(stream uint16, name string, data object) {
	p.t.Helper()
	fields := maps.Clone(data)
	if stream != 0 {
		fields["stream"] = stream
	}
	if c.SocketKind(name) == "control" {
		fields["messageId"] = id()
	}
	raw, err := json.Marshal([2]any{name, fields})
	check(p.t, err)
	p.write(ws.OpText, raw)
}

func (p client) packet() (uint16, string, object) {
	p.t.Helper()
	typ, raw, err := p.Read(p.ctx)
	check(p.t, err)
	var pair []json.RawMessage
	check(p.t, json.Unmarshal(raw, &pair))
	if typ != ws.OpText || len(pair) != 2 {
		p.t.Fatal("bad socket tuple")
	}
	var name string
	var fields object
	check(p.t, json.Unmarshal(pair[0], &name))
	check(p.t, json.Unmarshal(pair[1], &fields))
	if fields == nil || c.SocketKind(name) == "" {
		p.t.Fatal("bad event", name)
	}
	stream, _ := fields["stream"].(float64)
	delete(fields, "stream")
	return uint16(stream), name, fields
}

func (p client) read(stream uint16, v any) {
	p.t.Helper()
	got, name, fields := p.packet()
	if got != stream {
		p.t.Fatal("bad stream", got)
	}
	env := object{"type": name, "data": fields}
	if name == c.MessageTypeStateUpdate {
		env["kind"] = name
		for _, k := range []string{"lane", "generation", "sequence", "tick", "ack"} {
			env[k] = fields[k]
			delete(fields, k)
		}
	}
	raw, err := json.Marshal(env)
	check(p.t, err)
	check(p.t, json.Unmarshal(raw, v))
}

func (p client) query(name string, data object) object {
	p.t.Helper()
	p.command(0, name, data)
	stream, got, fields := p.packet()
	key := map[string]string{c.MessageTypeCreateRoom: "createdRoom", c.MessageTypeJoinRoom: "joinedRoom", c.MessageTypeStartSession: "startedSession"}[name]
	result, ok := fields[key].(object)
	if stream != 0 || got != name || fields["requestId"] == nil || !ok {
		p.t.Fatal("failed", name, fields["error"])
	}
	return result
}

func guestToken(t *testing.T, url string) string {
	t.Helper()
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
	return token
}

func (p client) connected() c.PlayerConnectedData {
	p.t.Helper()
	var event c.PlayerConnected
	p.read(0, &event)
	if event.Type != c.MessageTypePlayerConnected || event.Data.Region == "" || event.Data.Player.PlayerID == "" || event.Data.Player.ConnectionID == "" {
		p.t.Fatal("bad admission", event)
	}
	return event.Data
}

func guest(t *testing.T, url string, inspector ...string) client {
	t.Helper()
	authority := url
	if len(inspector) > 0 {
		authority = inspector[0]
	}
	token := guestToken(t, authority)
	p := connect(t, url)
	p.command(0, c.MessageTypeConnect, object{"token": token})
	p.connected()
	return p
}

func (p client) join(code any) string {
	result := p.query(c.MessageTypeJoinRoom, object{"roomId": code, "role": "player", "simulationEncodings": []string{"json"}, "idempotencyKey": id()})
	data := object{"protocol": 1, "supported": []int{1}, "schemaHash": hash, "clientBuild": "web", "simulationEncodings": []string{"json"}, "nextInputSequence": "1", "ticket": string(id())}
	p.command(1, c.MessageTypeAttach, data)
	var refusal struct {
		Data struct{ Error struct{ Code string } }
	}
	p.read(1, &refusal)
	if refusal.Data.Error.Code != "forbidden" {
		p.t.Fatal(refusal)
	}
	data["ticket"] = result["ticket"]
	p.command(1, c.MessageTypeAttach, data)
	var ack c.AttachAck
	p.read(1, &ack)
	if ack.Type != c.MessageTypeAttachAck || len(ack.Data.Roster) == 0 || ack.Data.TickRate != 30 {
		p.t.Fatal(ack)
	}
	return result["ticket"].(string)
}

func (p client) resync() {
	p.send(1, c.InputFrame{Lane: "unreliable-sequenced", Kind: c.MessageTypeInputFrame, Generation: "1", Sequence: "1", Tick: "1", Ack: c.Ack{AckSequence: "1"}, Data: c.InputFrameData{Entries: []c.InputEntry{}, Resync: true}})
}

func (p client) state(ack c.Counter, n int) snapshot {
	for {
		var frame c.StateUpdate
		p.read(1, &frame)
		if frame.Kind != c.MessageTypeStateUpdate {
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
