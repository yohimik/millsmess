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

	tcp "github.com/maurice2k/tcpserver"
	"github.com/staringfun/millsmess/pkg/ports"
)

const maxPayload = 256 << 10

// Handler can also be installed directly with tcpserver.Server.SetRequestHandler.
// The caller owns the connection and closes it when the handler returns.
func Handler(ctx context.Context, receive ports.FrameHandler) tcp.RequestHandlerFunc {
	return func(c tcp.Connection) {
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
			if _, err := io.ReadFull(c, header[:]); err != nil {
				return
			}
			size := binary.BigEndian.Uint32(header[:])
			if size < 2 || size > maxPayload+1 {
				return
			}
			if cap(frame) < int(size) {
				frame = make([]byte, size)
			}
			if _, err := io.ReadFull(c, frame[:size]); err != nil || frame[0] > 1 {
				return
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
}

func (n Native) Run(parent context.Context, receive ports.FrameHandler, addresses ...string) error {
	if len(addresses) == 0 || receive == nil {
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
	handle := Handler(ctx, receive)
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
