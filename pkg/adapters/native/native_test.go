package native_test

import (
	"bytes"
	"context"
	"io"
	"net"
	"os"
	"testing"
	"time"

	"github.com/panjf2000/gnet/v2"

	"github.com/staringfun/millsmess/pkg/adapters/native"
)

func endpoint(t *testing.T, network string) string {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	ready := make(chan gnet.Engine, 1)
	done := make(chan error, 1)
	n := native.Native{Ready: func(e gnet.Engine) { ready <- e }}
	receive := func(addr net.Addr, stream byte, payload []byte) []byte {
		if addr.Network() != network || stream > 1 {
			t.Error("unexpected route")
		}
		return payload
	}
	go func() { done <- n.Run(ctx, receive, network+"://127.0.0.1:0") }()
	var e gnet.Engine
	select {
	case e = <-ready:
	case err := <-done:
		cancel()
		t.Fatalf("boot: %v", err)
	case <-time.After(5 * time.Second):
		cancel()
		t.Fatal("boot timeout")
	}
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(5 * time.Second):
			t.Error("shutdown timeout")
		}
	})
	fd, err := e.Dup()
	if err != nil {
		t.Fatal(err)
	}
	f := os.NewFile(uintptr(fd), "listener")
	defer f.Close()
	if network == "udp" {
		c, err := net.FilePacketConn(f)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		return c.LocalAddr().String()
	}
	l, err := net.FileListener(f)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().String()
}

func dial(t *testing.T, network, addr string) net.Conn {
	t.Helper()
	c, err := net.DialTimeout(network, addr, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	c.SetDeadline(time.Now().Add(3 * time.Second))
	return c
}

func TestTCPFraming(t *testing.T) {
	addr := endpoint(t, "tcp")
	c := dial(t, "tcp", addr)
	data := []byte{0, 0, 0, 3, 1, 7, 9, 0, 0, 0, 2, 0, 8}
	if _, err := c.Write(data[:5]); err != nil {
		t.Fatal(err)
	}
	c.SetReadDeadline(time.Now().Add(50 * time.Millisecond))
	b := make([]byte, len(data))
	if _, err := c.Read(b); !os.IsTimeout(err) {
		t.Fatal("partial record", err)
	}
	c.SetReadDeadline(time.Now().Add(3 * time.Second))
	if _, err := c.Write(data[5:]); err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadFull(c, b); err != nil || !bytes.Equal(b, data) {
		t.Fatal(err, b)
	}
	for _, bad := range [][]byte{{0, 0, 0, 1}, {0, 4, 0, 2}, {0, 0, 0, 2, 2, 1}} {
		conn := dial(t, "tcp", addr)
		if _, err := conn.Write(bad); err != nil {
			t.Fatal(err)
		}
		if _, err := conn.Read(b); err == nil || os.IsTimeout(err) {
			t.Fatal("invalid record", err)
		}
	}
}

func TestUDPDatagramLimit(t *testing.T) {
	c := dial(t, "udp", endpoint(t, "udp"))
	buf := bytes.Repeat([]byte{7}, 1201)
	if _, err := c.Write(buf); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Write(buf[:1200]); err != nil {
		t.Fatal(err)
	}
	got := make([]byte, len(buf))
	if n, err := c.Read(got); err != nil || n != 1200 || !bytes.Equal(buf[:1200], got[:n]) {
		t.Fatal(n, err)
	}
}
