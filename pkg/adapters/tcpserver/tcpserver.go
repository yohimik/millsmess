// Package tcpserver adapts maurice2k/tcpserver connections to Engine records.
package tcpserver

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"strings"
	"sync"
	"time"

	tcp "github.com/maurice2k/tcpserver"
	"github.com/yohimik/millsmess/pkg/ports"
)

const maxPayload = 256 << 10

// Handler can also be installed directly with tcpserver.Server.SetRequestHandler.
// The caller owns the connection and closes it when the handler returns.
func Handler(ctx context.Context, receive ports.FrameHandler) tcp.RequestHandlerFunc {
	return handler(ctx, receive, nil)
}

func handler(ctx context.Context, receive ports.FrameHandler, game ports.GamePacket) tcp.RequestHandlerFunc {
	return func(c tcp.Connection) {
		var write sync.Mutex
		send := func(body []byte) bool {
			write.Lock()
			defer write.Unlock()
			c.SetWriteDeadline(time.Now().Add(2 * time.Second))
			_, err := c.Write(Record(body))
			return err == nil
		}
		// tcpserver may recycle the connection as soon as the handler returns.
		closed := make(chan struct{})
		stop := context.AfterFunc(ctx, func() {
			c.Close()
			close(closed)
		})
		defer func() {
			if !stop() {
				<-closed
			}
		}()
		var header [4]byte
		var frame []byte
		for ctx.Err() == nil {
			if game != nil {
				c.SetReadDeadline(time.Now().Add(12 * time.Second))
			}
			if _, err := io.ReadFull(c, header[:]); err != nil {
				return
			}
			size := binary.BigEndian.Uint32(header[:])
			if size < 2 || size > maxPayload+1 || game != nil && size > 1201 {
				return
			}
			if cap(frame) < int(size) {
				frame = make([]byte, size)
			}
			if _, err := io.ReadFull(c, frame[:size]); err != nil || frame[0] > 1 {
				return
			}
			if game != nil {
				if frame[0] != 1 {
					return
				}
				game(c.GetClientAddr().String(), frame[1:size], send)
				continue
			}
			reply := receive(c.GetClientAddr(), frame[0], frame[1:size])
			if len(reply) == 0 || len(reply) > maxPayload {
				continue
			}
			binary.BigEndian.PutUint32(header[:], uint32(len(reply)+1))
			packet := net.Buffers{header[:], frame[:1], reply}
			if _, err := packet.WriteTo(c); err != nil {
				return
			}
		}
	}
}

// Native accepts tcp:// endpoints only. Ready runs once per bound listener.
type Native struct {
	Ready func(net.Addr)
	game  ports.GamePacket
}

func (n Native) Run(parent context.Context, receive ports.FrameHandler, addresses ...string) error {
	if len(addresses) == 0 || receive == nil && n.game == nil {
		return errors.New("tcpserver requires a TCP endpoint and frame handler")
	}
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	var listeners []net.Listener
	var config net.ListenConfig
	for _, endpoint := range addresses {
		addr, ok := strings.CutPrefix(endpoint, "tcp://")
		if !ok || addr == "" {
			return errors.New("expected tcp://host:port")
		}
		l, err := config.Listen(ctx, "tcp", addr)
		if err != nil {
			return err
		}
		defer l.Close()
		listeners = append(listeners, l)
	}

	// v1.2.0 Server.Shutdown races with Serve and does not drain its workers.
	// Own listener lifetime here and use the same TCPConn and handler as an
	// externally managed tcpserver.Server.
	handle := handler(ctx, receive, n.game)
	var workers sync.WaitGroup
	errs := make(chan error, len(listeners))
	for _, l := range listeners {
		if n.Ready != nil {
			n.Ready(l.Addr())
		}
		workers.Go(func() {
			stop := context.AfterFunc(ctx, func() { l.Close() })
			defer stop()
			for {
				raw, err := l.Accept()
				if err != nil {
					if ctx.Err() == nil {
						errs <- err
						cancel()
					}
					return
				}
				workers.Go(func() {
					defer raw.Close()
					c := &tcp.TCPConn{}
					c.Reset(raw)
					c.SetContext(&ctx)
					c.Start()
					handle(c)
				})
			}
		})
	}
	workers.Wait()
	close(errs)
	return <-errs
}

// Record encodes a stream-one session packet for the native client.
func Record(body []byte) []byte {
	frame := binary.BigEndian.AppendUint32(nil, uint32(len(body)+1))
	return append(append(frame, 1), body...)
}

func (n Native) ListenGame(ctx context.Context, addr string, receive ports.GamePacket) (net.Addr, error) {
	ready := make(chan net.Addr, 1)
	done := make(chan error, 1)
	n.Ready = func(bound net.Addr) { ready <- bound }
	n.game = receive
	go func() { done <- n.Run(ctx, nil, "tcp://"+addr) }()
	select {
	case err := <-done:
		return nil, err
	case bound := <-ready:
		return bound, nil
	}
}
