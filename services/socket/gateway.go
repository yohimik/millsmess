package socket

import (
	"context"
	"encoding/binary"
	"net/http"
	"strings"
	"time"

	"github.com/coder/websocket"
	"github.com/staringfun/millsmess/pkg/bus"
)

// Stream zero carries control. Non-zero stream IDs are allocated by the client.
type Stream struct{ conn *websocket.Conn }

func (s Stream) Write(ctx context.Context, id uint16, body []byte) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	return s.conn.Write(ctx, websocket.MessageBinary, append(binary.BigEndian.AppendUint16(nil, id), body...))
}
func (s Stream) Read(ctx context.Context) (uint16, []byte, error) {
	typ, buf, err := s.conn.Read(ctx)
	if err != nil {
		return 0, nil, err
	}
	if typ != websocket.MessageBinary || len(buf) < 3 || len(buf) > 65538 {
		return 0, nil, bus.ErrPayload
	}
	return binary.BigEndian.Uint16(buf), buf[2:], nil
}

// Gateway enforces same-origin upgrades and the v1 binary envelope.
func (s *Service) Gateway(run func(context.Context, Stream)) http.HandlerFunc {
	return Accept(s.Context(), run)
}

// Accept also serves the private gateway link on Engine.
func Accept(parent context.Context, run func(context.Context, Stream)) http.HandlerFunc {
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
		run(ctx, Stream{conn})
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
func Dial(ctx context.Context, url string, headers http.Header) (Stream, error) {
	conn, _, err := websocket.Dial(ctx, url, &websocket.DialOptions{HTTPHeader: headers, Subprotocols: []string{"mme.v1"}})
	if err != nil {
		return Stream{}, err
	}
	conn.SetReadLimit(65538)
	return Stream{conn}, nil
}

func (s Stream) Close() { s.conn.CloseNow() }
