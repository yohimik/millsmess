package dgrrws

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	handshake "github.com/gobwas/ws"
	"github.com/staringfun/millsmess/pkg/bus"
	"github.com/staringfun/millsmess/pkg/ports"
)

func TestUpgradeAndDial(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	transport := Transport{}
	echo := transport.Accept(ctx, func(ctx context.Context, s ports.Stream) {
		for range 2 {
			id, data, err := s.Read(ctx)
			if err != nil {
				t.Error(err)
				return
			}
			if err = s.Write(ctx, id, data); err != nil {
				t.Error(err)
				return
			}
		}
	})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Mme-Connection") != "private" {
			t.Error("missing header")
		}
		echo(w, r)
	}))
	defer server.Close()
	endpoint := "ws" + strings.TrimPrefix(server.URL, "http")
	headers := http.Header{"X-Mme-Connection": {"private"}, "Origin": {server.URL}}
	s, err := transport.Dial(ctx, endpoint, headers)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for i, body := range [][]byte{{5}, bytes.Repeat([]byte{7}, 65536)} {
		streamID := uint16(i * 65535)
		if err := s.Write(ctx, streamID, body); err != nil {
			t.Fatal(err)
		}
		id, got, err := s.Read(ctx)
		if err != nil || id != streamID || !bytes.Equal(got, body) {
			t.Fatal(err, id, len(got))
		}
	}
	if _, _, err = s.Read(ctx); err == nil {
		t.Fatal("missing disconnect")
	}
	headers.Set("Origin", "https://other.invalid")
	if s, err := transport.Dial(ctx, endpoint, headers); err == nil {
		s.Close()
		t.Fatal("foreign origin accepted")
	}
}

func TestProtocolRequired(t *testing.T) {
	transport := Transport{}
	handler := transport.Accept(t.Context(), func(context.Context, ports.Stream) { t.Error("invalid upgrade") })
	for _, p := range []string{"mme.v2", "mme.v2, mme.v1"} {
		req := httptest.NewRequest("GET", "http://localhost", nil)
		req.Header.Set("Sec-WebSocket-Protocol", p)
		w := httptest.NewRecorder()
		handler(w, req)
		if w.Code < 400 {
			t.Fatal(w.Code)
		}
	}
	// A successful HTTP upgrade without the requested subprotocol must fail.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, _, _, err := handshake.UpgradeHTTP(r, w)
		if err != nil {
			t.Error(err)
			return
		}
		conn.Close()
	}))
	defer server.Close()
	if _, err := transport.Dial(t.Context(), "ws"+server.URL[4:], nil); !errors.Is(err, bus.ErrPayload) {
		t.Fatal(err)
	}
}

// Feed literal wire bytes independently of dgrr's encoder.
func frames(t *testing.T, data []byte) (*stream, *bytes.Buffer) {
	t.Helper()
	a, b := net.Pipe()
	t.Cleanup(func() { a.Close(); b.Close() })
	out := new(bytes.Buffer)
	return &stream{conn: a, reader: bufio.NewReader(bytes.NewReader(data)), writer: bufio.NewWriter(out), client: true}, out
}

func TestFragmentsAndControl(t *testing.T) {
	s, out := frames(t, []byte{2, 1, 1, 0x89, 1, 5, 0x8a, 0, 0x80, 2, 2, 9, 0x88, 0})
	id, body, err := s.Read(t.Context())
	if err != nil || id != 258 || !bytes.Equal(body, []byte{9}) {
		t.Fatal(id, body, err)
	}
	pong, err := handshake.ReadFrame(out)
	if err != nil || pong.Header.OpCode != handshake.OpPong || !pong.Header.Masked || !bytes.Equal(handshake.UnmaskFrame(pong).Payload, []byte{5}) {
		t.Fatal(err, pong)
	}
	if _, _, err := s.Read(t.Context()); err != io.EOF {
		t.Fatal(err)
	}
	reply, err := handshake.ReadFrame(out)
	if err != nil || reply.Header.OpCode != handshake.OpClose {
		t.Fatal(err, reply)
	}
}

func TestInvalidFrames(t *testing.T) {
	tooBig := append([]byte{2, 126, 255, 255}, make([]byte, 65535)...)
	tooBig = append(tooBig, 0x80, 4, 0, 0, 0, 0)
	for _, wire := range [][]byte{
		{0x81, 3, 0, 0, 1}, {0x82, 2, 0, 0}, {0x80, 0}, {0xc2, 0}, {0x82, 128, 0, 0, 0, 0},
		{0x88, 1, 0}, {0x09, 0}, {0x82, 127, 0, 0, 0, 0, 0, 1, 0, 3}, tooBig,
	} {
		s, _ := frames(t, wire)
		if _, _, err := s.Read(t.Context()); err == nil {
			t.Fatal("invalid frame accepted", wire[:2])
		}
	}
}

func TestErrorsAndCancellation(t *testing.T) {
	s, _ := frames(t, []byte{0x89, 0})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := s.Read(ctx); err != context.Canceled {
		t.Fatal(err)
	}
	if err := s.Write(ctx, 0, []byte{1}); err != context.Canceled {
		t.Fatal(err)
	}
	if err := s.Write(t.Context(), 0, nil); err != bus.ErrPayload {
		t.Fatal(err)
	}
	s.writer = bufio.NewWriterSize(s.conn, 1)
	s.Close()
	if _, _, err := s.Read(t.Context()); err == nil {
		t.Fatal("pong succeeded after close")
	}
	if err := s.Write(t.Context(), 0, []byte{1}); err == nil {
		t.Fatal("write succeeded after close")
	}

	s, _ = frames(t, nil)
	s.reader = bufio.NewReader(s.conn)
	ctx, cancel = context.WithTimeout(t.Context(), 25*time.Millisecond)
	defer cancel()
	s.conn.SetReadDeadline(time.Now().Add(time.Second))
	if _, _, err := s.Read(ctx); err == nil || ctx.Err() == nil {
		t.Fatal(err)
	}
}
