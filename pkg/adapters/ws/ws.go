package ws

import (
	"context"
	"encoding/binary"
	"net/http"
	"strings"
	"time"

	"github.com/coder/websocket"

	"github.com/yohimik/millsmess/pkg/bus"
	"github.com/yohimik/millsmess/pkg/ports"
)

// Stream zero carries control. Non-zero stream IDs are allocated by the client.
type Transport struct{ Text bool }

type stream struct {
	conn *websocket.Conn
	text bool
}

func (s stream) Write(ctx context.Context, id uint16, body []byte) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if s.text {
		return s.conn.Write(ctx, websocket.MessageText, body)
	}
	return s.conn.Write(ctx, websocket.MessageBinary, append(binary.BigEndian.AppendUint16(nil, id), body...))
}
func (s stream) Read(ctx context.Context) (uint16, []byte, error) {
	typ, buf, err := s.conn.Read(ctx)
	if err != nil {
		return 0, nil, err
	}
	if s.text && typ == websocket.MessageText {
		return 0, buf, nil
	}
	if s.text || typ != websocket.MessageBinary || len(buf) < 3 || len(buf) > 65538 {
		return 0, nil, bus.ErrPayload
	}
	return binary.BigEndian.Uint16(buf), buf[2:], nil
}

// Accept also serves the private gateway link on Engine.
func (t Transport) Accept(parent context.Context, run func(context.Context, ports.Stream)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !offersV1(r) {
			http.Error(w, "version-mismatch", http.StatusBadRequest)
			return
		}
		conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{"mme.v1"}})
		if err != nil {
			return
		}
		defer conn.CloseNow()
		conn.SetReadLimit(65538)
		ctx, cancel := context.WithCancel(parent)
		defer cancel()
		run(ctx, stream{conn, t.Text})
	}
}

func offersV1(r *http.Request) bool {
	for _, h := range r.Header.Values("Sec-WebSocket-Protocol") {
		for _, token := range strings.Split(h, ",") {
			if strings.TrimSpace(token) == "mme.v1" {
				return true
			}
		}
	}
	return false
}

// Dial opens a private gateway link.
func (Transport) Dial(ctx context.Context, url string, headers http.Header) (ports.Stream, error) {
	conn, _, err := websocket.Dial(ctx, url, &websocket.DialOptions{HTTPHeader: headers, Subprotocols: []string{"mme.v1"}})
	if err != nil {
		return nil, err
	}
	conn.SetReadLimit(65538)
	return stream{conn, false}, nil
}

func (s stream) Close() { s.conn.CloseNow() }
