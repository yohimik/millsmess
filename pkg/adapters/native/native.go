package native

import (
	"context"
	"encoding/binary"
	"time"

	"github.com/panjf2000/gnet/v2"

	"github.com/staringfun/millsmess/pkg/ports"
)

// Native is the event-loop boundary for TCP records and UDP datagrams.
// Receive runs on the event loop: copy any retained bytes and never block it.
// UDP delivers opaque datagrams to the caller's secure record layer only.
type Native struct {
	gnet.BuiltinEventEngine
	receive ports.FrameHandler
	Ready   func(gnet.Engine)
}

func (n *Native) OnBoot(e gnet.Engine) gnet.Action {
	if n.Ready != nil {
		n.Ready(e)
	}
	return gnet.None
}

func (n *Native) OnTraffic(c gnet.Conn) gnet.Action {
	if c.RemoteAddr().Network() == "udp" {
		buf, _ := c.Next(-1)
		if len(buf) > 0 && len(buf) <= 1200 {
			if reply := n.receive(c.RemoteAddr(), 0, buf); len(reply) > 0 && len(reply) <= 1200 {
				c.Write(reply)
			}
		}
		return gnet.None
	}
	for c.InboundBuffered() >= 4 {
		head, _ := c.Peek(4)
		size := int(binary.BigEndian.Uint32(head))
		if size < 2 || size > 256<<10+1 {
			return gnet.Close
		}
		if c.InboundBuffered() < 4+size {
			break
		}
		frame, _ := c.Next(4 + size)
		stream := frame[4]
		if stream > 1 {
			return gnet.Close
		}
		if reply := n.receive(c.RemoteAddr(), stream, frame[5:]); len(reply) > 0 && len(reply) <= 256<<10 {
			buf := binary.BigEndian.AppendUint32(nil, uint32(1+len(reply)))
			c.Write(append(append(buf, stream), reply...))
		}
	}
	return gnet.None
}

// Run binds only the requested endpoints, for example tcp://127.0.0.1:9100.
// Callers must explicitly opt into UDP. No listener is enabled by default.
func (n Native) Run(ctx context.Context, receive ports.FrameHandler, addresses ...string) error {
	n.receive = receive
	ready := n.Ready
	n.Ready = func(e gnet.Engine) {
		if ready != nil {
			ready(e)
		}
		context.AfterFunc(ctx, func() {
			deadline, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			e.Stop(deadline)
		})
	}
	return gnet.Rotate(&n, addresses, gnet.WithNumEventLoop(2))
}
