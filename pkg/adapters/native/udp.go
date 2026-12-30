package native

import (
	"context"
	"errors"
	"net"
	"time"

	"github.com/yohimik/millsmess/pkg/ports"
)

type UDP struct {
	// Active checks the routing ID before dispatch. Engine authenticates
	// the complete sealed record before binding the remote address.
	Active func([8]byte) bool
}

func (a UDP) ListenGame(ctx context.Context, addr string, receive ports.GamePacket) (net.Addr, error) {
	if a.Active == nil || receive == nil {
		return nil, errors.New("UDP listener requires routing and receive callbacks")
	}
	local, err := net.ResolveUDPAddr("udp", addr)
	if err != nil {
		return nil, err
	}
	conn, err := net.ListenUDP("udp", local)
	if err != nil {
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	go func() {
		defer stop()
		defer conn.Close()
		// Read the entire datagram, including oversized packets. A truncated
		// prefix must never be accepted as a valid maximum-size record.
		var buf [65536]byte
		for {
			n, remote, err := conn.ReadFromUDPAddrPort(buf[:])
			if err != nil {
				return
			}
			if n < 45 || n > 1200 || !a.Active([8]byte(buf[:8])) {
				continue
			}
			// Engine retains send for snapshots. Capture this packet's
			// address by value, independently of the reused receive buffer.
			receive(remote.String(), buf[:n:n], func(data []byte) bool {
				if len(data) < 45 || len(data) > 1200 || ctx.Err() != nil {
					return false
				}
				_, err := conn.WriteToUDPAddrPort(data, remote)
				return err == nil
			})
		}
	}()
	return conn.LocalAddr(), nil
}

// DialGame sends one sealed record per datagram. The connected socket
// receives replies only from the selected Engine. Receive borrows its input.
func DialGame(ctx context.Context, addr string, id [8]byte, receive func([]byte)) (func([]byte) error, error) {
	if receive == nil {
		return nil, errors.New("UDP requires a receive callback")
	}
	conn, err := (&net.Dialer{Timeout: 4 * time.Second}).DialContext(ctx, "udp", addr)
	if err != nil {
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	go func() {
		defer stop()
		defer conn.Close()
		var buf [65536]byte
		for {
			n, err := conn.Read(buf[:])
			if err != nil {
				return
			}
			if n >= 45 && n <= 1200 && [8]byte(buf[:8]) == id {
				receive(buf[:n:n])
			}
		}
	}()
	return func(data []byte) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if len(data) < 45 || len(data) > 1200 || [8]byte(data[:8]) != id {
			return errors.New("invalid sealed UDP record")
		}
		conn.SetWriteDeadline(time.Now().Add(2 * time.Second))
		_, err := conn.Write(data)
		return err
	}, nil
}
