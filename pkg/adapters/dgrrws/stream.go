package dgrrws

import (
	"bufio"
	"context"
	"encoding/binary"
	"io"
	"net"
	"sync"
	"time"

	ws "github.com/dgrr/websocket"
	"github.com/yohimik/millsmess/pkg/bus"
)

const maxMessage = 2 + 65536

type stream struct {
	text    bool
	client  bool
	conn    net.Conn
	reader  *bufio.Reader
	writer  *bufio.Writer
	writeMu sync.Mutex
}

func (s *stream) Close() { s.conn.Close() }

func (s *stream) Write(ctx context.Context, id uint16, body []byte) error {
	if len(body) == 0 || len(body) > maxMessage-2 {
		return bus.ErrPayload
	}
	if s.text {
		return s.send(ctx, ws.CodeText, 0, body)
	}
	return s.send(ctx, ws.CodeBinary, id, body)
}

// Control replies and gameplay updates may share the same writer.
func (s *stream) send(ctx context.Context, code ws.Code, id uint16, body []byte) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	stop := context.AfterFunc(ctx, s.Close)
	defer stop()
	s.conn.SetWriteDeadline(time.Now().Add(2 * time.Second))
	f := ws.AcquireFrame()
	defer ws.ReleaseFrame(f)
	f.SetFin()
	f.SetCode(code)
	if code == ws.CodeBinary {
		f.Write([]byte{byte(id >> 8), byte(id)})
	}
	f.Write(body)
	if s.client {
		f.Mask()
	}
	if _, err := f.WriteTo(s.writer); err != nil {
		return err
	}
	return s.writer.Flush()
}

func (s *stream) Read(ctx context.Context) (uint16, []byte, error) {
	if err := ctx.Err(); err != nil {
		return 0, nil, err
	}
	stop := context.AfterFunc(ctx, s.Close)
	defer stop()
	f := ws.AcquireFrame()
	defer ws.ReleaseFrame(f)
	var message []byte
	next := ws.CodeBinary
	if s.text {
		next = ws.CodeText
	}
	for {
		f.Reset()
		f.SetPayloadSize(maxMessage)
		if _, err := f.ReadFrom(s.reader); err != nil {
			return 0, nil, err
		}
		if f.IsMasked() == s.client || f.HasRSV1() || f.HasRSV2() || f.HasRSV3() ||
			(f.IsControl() && (!f.IsFin() || f.PayloadLen() > 125)) {
			return 0, nil, bus.ErrPayload
		}
		if f.IsMasked() {
			f.Unmask()
		}
		switch f.Code() {
		case ws.CodePing:
			if err := s.send(ctx, ws.CodePong, 0, f.Payload()); err != nil {
				return 0, nil, err
			}
		case ws.CodePong:
			continue
		case ws.CodeClose:
			if f.PayloadLen() == 1 {
				return 0, nil, bus.ErrPayload
			}
			_ = s.send(ctx, ws.CodeClose, 0, nil)
			return 0, nil, io.EOF
		case next:
			if len(message)+f.PayloadLen() > maxMessage {
				return 0, nil, bus.ErrPayload
			}
			message = append(message, f.Payload()...)
			if f.IsFin() {
				if s.text {
					return 0, message, nil
				}
				if len(message) < 3 {
					return 0, nil, bus.ErrPayload
				}
				return binary.BigEndian.Uint16(message), message[2:], nil
			}
			next = ws.CodeContinuation
		default:
			return 0, nil, bus.ErrPayload
		}
	}
}
