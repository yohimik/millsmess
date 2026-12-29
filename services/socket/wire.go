package socket

import (
	"context"
	"encoding/json"
	"unicode/utf8"

	c "github.com/yohimik/millsmess/pkg/contracts"
)

// Only the public WebSocket uses tuples. Service links keep typed envelopes
// and private stream framing. Rebuild routing metadata at the trust boundary.
type publicStream struct{ Stream }

func (s publicStream) Read(ctx context.Context) (uint16, []byte, error) {
	_, raw, err := s.Stream.Read(ctx)
	if err != nil {
		return 0, nil, err
	}
	return unpack(raw)
}

func unpack(raw []byte) (uint16, []byte, error) {
	var pair []json.RawMessage
	var name string
	var fields map[string]json.RawMessage
	if len(raw) > 65536 || !utf8.Valid(raw) || json.Unmarshal(raw, &pair) != nil || len(pair) != 2 ||
		json.Unmarshal(pair[0], &name) != nil || json.Unmarshal(pair[1], &fields) != nil || fields == nil {
		return 0, nil, invalid
	}
	var stream uint16
	if field, ok := fields["stream"]; ok {
		if string(field) == "null" || json.Unmarshal(field, &stream) != nil {
			return 0, nil, invalid
		}
		delete(fields, "stream")
	}
	env := map[string]any{"data": fields}
	switch c.SocketKind(name) {
	case "control":
		mid := newMessageID()
		if field, ok := fields["messageId"]; ok {
			if string(field) == "null" || json.Unmarshal(field, &mid) != nil {
				return 0, nil, invalid
			}
			delete(fields, "messageId")
		}
		env["type"], env["messageId"], env["correlationId"], env["occurredAt"], env["version"] = name, mid, c.CorrelationID(mid), now(), c.ProtocolVersion
	case "frame":
		env["kind"] = name
		for _, k := range []string{"lane", "generation", "sequence", "tick", "ack"} {
			if value, ok := fields[k]; ok {
				env[k] = value
				delete(fields, k)
			}
		}
	default:
		return 0, nil, invalid
	}
	body, err := json.Marshal(env)
	return stream, body, err
}

func (s publicStream) Write(ctx context.Context, stream uint16, raw []byte) error {
	var env map[string]json.RawMessage
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &env) != nil || json.Unmarshal(env["data"], &fields) != nil || fields == nil {
		return invalid
	}
	name := env["type"]
	if name == nil {
		name = env["kind"]
		for _, k := range []string{"lane", "generation", "sequence", "tick", "ack"} {
			if value, ok := env[k]; ok {
				fields[k] = value
			}
		}
	}
	if stream != 0 {
		fields["stream"], _ = json.Marshal(stream)
	}
	wire, err := json.Marshal([2]any{name, fields})
	if err != nil || len(wire) > 65536 {
		return invalid
	}
	return s.Stream.Write(ctx, 0, wire)
}
