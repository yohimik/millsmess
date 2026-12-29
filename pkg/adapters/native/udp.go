package native

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"time"

	kcp "github.com/xtaci/kcp-go/v5"
	"github.com/yohimik/millsmess/pkg/ports"
)

// KCP uses the reliable path only for the first sealed five-byte probe.
// OOB needs FEC framing enabled, but never generates parity or retransmits.
const (
	KCPOptions   = "AQ=="
	probeSize    = 44 + 5
	dataShards   = 10
	parityShards = 1
)

type UDP struct {
	// Active restricts listener allocation to routing IDs issued at Attach.
	Active func([8]byte) bool
}

type packets struct {
	net.PacketConn
	active  func([8]byte) bool
	receive ports.GamePacket
}

func (p packets) ReadFrom(buf []byte) (int, net.Addr, error) {
	for {
		n, remote, err := p.PacketConn.ReadFrom(buf)
		if err != nil {
			return 0, nil, err
		}
		// Check the routing prefix before KCP can allocate a conversation.
		// The enclosed record still needs authentication in the Engine.
		if n > 9 && buf[0] == 1 && p.active([8]byte(buf[1:9])) {
			return copy(buf, buf[9:n]), remote, nil
		}
		if n >= 45 && n <= 1200 && p.active([8]byte(buf[:8])) {
			p.receive(remote.String(), buf[:n], func(data []byte) bool {
				_, err := p.WriteTo(data, remote)
				return err == nil
			})
		}
	}
}

// Only client-to-server traffic needs the routing prefix. Earlier clients
// send the sealed record directly and keep their original response format.
type routed struct {
	net.PacketConn
	id [8]byte
}

func (r routed) WriteTo(data []byte, addr net.Addr) (int, error) {
	if len(data) > 1232 {
		return 0, io.ErrShortBuffer
	}
	var packet [1241]byte // 1232 byte KCP MTU and nine routing bytes
	packet[0] = 1
	copy(packet[1:], r.id[:])
	copy(packet[9:], data)
	n, err := r.PacketConn.WriteTo(packet[:9+len(data)], addr)
	return max(0, n-9), err
}

func (a UDP) ListenGame(ctx context.Context, addr string, receive ports.GamePacket) (net.Addr, error) {
	if a.Active == nil || receive == nil {
		return nil, errors.New("UDP listener requires routing and receive callbacks")
	}
	conn, err := net.ListenPacket("udp", addr)
	if err != nil {
		return nil, err
	}
	listener, err := kcp.ServeConn(nil, dataShards, parityShards, packets{conn, a.Active, receive})
	if err != nil {
		conn.Close()
		return nil, err
	}
	context.AfterFunc(ctx, func() { conn.Close(); listener.Close() })
	go func() {
		for {
			s, err := listener.AcceptKCP()
			if err != nil {
				return
			}
			go serveGame(s, receive)
		}
	}()
	return conn.LocalAddr(), nil
}

func serveGame(s *kcp.UDPSession, receive ports.GamePacket) {
	defer s.Close()
	remote := s.RemoteAddr().String()
	send := func(data []byte) bool { return len(data) <= 1200 && s.SendOOB(data) == nil }
	var probe [probeSize]byte
	s.SetReadDeadline(time.Now().Add(3 * time.Second))
	// Each open game path sends a probe every second. Only the initial probe
	// belongs on the stream. Its read deadline also bounds abandoned sessions.
	touch := func() { s.SetReadDeadline(time.Now().Add(10 * time.Second)) }
	s.SetOOBHandler(func(data []byte) {
		if len(data) >= 45 && len(data) <= 1200 {
			touch()
			receive(remote, data, send)
		}
	})
	if _, err := io.ReadFull(s, probe[:]); err != nil {
		return
	}
	touch()
	receive(remote, probe[:], send)
	s.Read(probe[:1])
}

// DialGame binds the receiver before the first probe to allow immediate replies.
func DialGame(ctx context.Context, addr string, id [8]byte, receive func([]byte)) (func([]byte) error, error) {
	remote, err := net.ResolveUDPAddr("udp", addr)
	if err != nil {
		return nil, err
	}
	network := "udp4"
	if remote.IP.To4() == nil {
		network = "udp6"
	}
	conn, err := net.ListenUDP(network, nil)
	if err != nil {
		return nil, err
	}
	var conv [4]byte
	rand.Read(conv[:])
	s, err := kcp.NewConn4(binary.LittleEndian.Uint32(conv[:]), remote, nil, dataShards, parityShards, true, routed{conn, id})
	if err != nil {
		conn.Close()
		return nil, err
	}
	context.AfterFunc(ctx, func() { s.Close() })
	s.SetNoDelay(1, 10, 2, 1)
	s.SetOOBHandler(receive)
	first := true
	// The native client's record writer serializes calls in sequence order.
	return func(data []byte) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if len(data) < 45 || len(data) > 1200 || (first && len(data) != probeSize) {
			return errors.New("invalid sealed UDP record length")
		}
		if first {
			first = false
			_, err := s.Write(data)
			return err
		}
		return s.SendOOB(data)
	}, nil
}
