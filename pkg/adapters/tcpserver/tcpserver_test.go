package tcpserver

import (
	"bytes"
	"context"
	"io"
	"net"
	"testing"
	"time"

	tcp "github.com/maurice2k/tcpserver"
)

func echo(_ net.Addr, _ byte, p []byte) []byte { return p }

func TestRecordsAndShutdown(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	ready := make(chan net.Addr, 2)
	done := make(chan error, 1)
	driver := Native{Ready: func(a net.Addr) { ready <- a }}
	const address = "tcp://127.0.0.1:0"
	go func() {
		done <- driver.Run(ctx, func(a net.Addr, stream byte, p []byte) []byte {
			if a.Network() != "tcp" || stream > 1 {
				t.Error("route")
			}
			if p[0] == 0 {
				return nil
			}
			return p
		}, address, address)
	}()
	for range 2 {
		var addr string
		select {
		case a := <-ready:
			addr = a.String()
		case err := <-done:
			t.Fatal(err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		dial := func() net.Conn {
			c, err := net.DialTimeout("tcp", addr, time.Second)
			if err != nil {
				t.Fatal(err)
			}
			c.SetDeadline(time.Now().Add(2 * time.Second))
			t.Cleanup(func() { c.Close() })
			return c
		}
		c := dial()
		// Suppress a reply, then split one record and coalesce the next one.
		c.Write([]byte{0, 0, 0, 2, 0, 0})
		data := []byte{0, 0, 0, 3, 1, 7, 9, 0, 0, 0, 2, 0, 8}
		c.Write(data[:5])
		c.Write(data[5:])
		got := make([]byte, len(data))
		if _, err := io.ReadFull(c, got); err != nil || !bytes.Equal(data, got) {
			t.Fatal(err, got)
		}
		for _, bad := range [][]byte{{0, 0, 0, 1}, {0, 4, 0, 2}, {0, 0, 0, 2, 2, 1}, {0, 0, 0, 4, 1}} {
			client := dial()
			client.Write(bad)
			client.(*net.TCPConn).CloseWrite()
			if _, err := client.Read(got); err != io.EOF {
				t.Fatalf("expected rejection %v: %v", bad, err)
			}
			client.Close()
		}
		// Leave the connection open with an incomplete record.
		c.Write(data[:1])
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("shutdown blocked")
	}
}

func TestInvalidListeners(t *testing.T) {
	for _, addrs := range [][]string{nil, {"udp://127.0.0.1:0"}, {"tcp://127.0.0.1:0", "tcp://bad:65536"}} {
		if (Native{}).Run(t.Context(), echo, addrs...) == nil {
			t.Fatal(addrs)
		}
	}
}

type brokenConn struct{ tcp.TCPConn }

func (*brokenConn) GetClientAddr() *net.TCPAddr { return &net.TCPAddr{} }
func (*brokenConn) Write([]byte) (int, error)   { return 0, io.ErrClosedPipe }

func TestHandlerStopsOnWriteFailure(t *testing.T) {
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	a.SetDeadline(time.Now().Add(time.Second))
	go b.Write([]byte{0, 0, 0, 2, 1, 9})
	Handler(t.Context(), echo)(&brokenConn{tcp.TCPConn{Conn: a}})
}
