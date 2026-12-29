package native

import (
	"bytes"
	"context"
	"net"
	"testing"
	"time"

	"github.com/yohimik/millsmess/pkg/ports"
)

func TestKCPAndLegacy(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	key := make([]byte, 32)
	client, server := NewRecords(key, "udp", true), NewRecords(key, "udp", false)
	oldKey := bytes.Repeat([]byte{1}, 32)
	old, oldPeer := NewRecords(oldKey, "udp", true), NewRecords(oldKey, "udp", false)
	listen := UDP{Active: func(id [8]byte) bool { return id == old.ID || id == client.ID }}
	echo := func(_ string, data []byte, send ports.GameSend) {
		peer := server
		if [8]byte(data[:8]) == old.ID {
			peer = oldPeer
		}
		if b := peer.Open(data); b != nil {
			send(peer.Seal(b))
		}
	}
	if _, err := listen.ListenGame(ctx, "invalid", echo); err == nil {
		t.Fatal("invalid listen address")
	}
	if _, err := (routed{}).WriteTo(make([]byte, 1233), nil); err == nil {
		t.Fatal("oversized KCP packet")
	}
	addr, err := listen.ListenGame(ctx, "127.0.0.1:0", echo)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := DialGame(ctx, "invalid", client.ID, nil); err == nil {
		t.Fatal("invalid address")
	}
	got := make(chan []byte, 5)
	send, err := DialGame(ctx, addr.String(), client.ID, func(b []byte) { got <- client.Open(b) })
	if err != nil {
		t.Fatal(err)
	}
	if err := send(client.Seal([]byte("bad"))); err == nil {
		t.Fatal("expected a five byte probe")
	}
	for _, n := range []int{5, 5, 1156, 7} {
		payload := bytes.Repeat([]byte{byte(n)}, n)
		if err := send(client.Seal(payload)); err != nil {
			t.Fatal(err)
		}
		select {
		case b := <-got:
			if !bytes.Equal(b, payload) {
				t.Fatalf("bad echo %d", len(b))
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("no response to %d bytes", n)
		}
	}
	conn, err := net.Dial("udp", addr.String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(time.Second))
	if _, err := conn.Write(make([]byte, 55)); err != nil {
		t.Fatal(err)
	}
	if _, err = conn.Write(old.Seal([]byte("previous"))); err != nil {
		t.Fatal(err)
	}
	var buf [1200]byte
	n, err := conn.Read(buf[:])
	if err != nil || string(old.Open(buf[:n])) != "previous" {
		t.Fatal(n, err)
	}

	cancel()
	if err := send(client.Seal([]byte("closed"))); err == nil {
		t.Fatal("send after shutdown")
	}
}
