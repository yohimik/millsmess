package native

import (
	"bytes"
	"context"
	"net"
	"testing"
	"time"

	"github.com/yohimik/millsmess/pkg/ports"
)

func TestUDPGameAndRawPeer(t *testing.T) {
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
	addr, err := listen.ListenGame(ctx, "127.0.0.1:0", echo)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := DialGame(ctx, "invalid", client.ID, nil); err == nil {
		t.Fatal("invalid address")
	}
	if _, err := DialGame(ctx, "invalid", client.ID, func([]byte) {}); err == nil {
		t.Fatal("invalid destination")
	}
	if _, err := listen.ListenGame(ctx, addr.String(), echo); err == nil {
		t.Fatal("duplicate listener")
	}
	got := make(chan []byte, 5)
	send, err := DialGame(ctx, addr.String(), client.ID, func(b []byte) { got <- client.Open(b) })
	if err != nil {
		t.Fatal(err)
	}
	for _, frame := range [][]byte{nil, client.Seal(make([]byte, 1157)), old.Seal([]byte("wrong path"))} {
		if err := send(frame); err == nil {
			t.Fatal("invalid datagram accepted")
		}
	}
	for _, n := range []int{5, 1, 1156, 7} {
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

func TestUDPRetainedSender(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	replies := make(chan ports.GameSend, 4)
	server := UDP{Active: func(id [8]byte) bool { return id[0] == 1 }}
	addr, err := server.ListenGame(ctx, "127.0.0.1:0", func(_ string, data []byte, send ports.GameSend) {
		if len(data) != 45 {
			t.Errorf("unexpected datagram size %d", len(data))
		}
		replies <- send
	})
	if err != nil {
		t.Fatal(err)
	}
	var clients []net.Conn
	var sends []ports.GameSend
	packet := make([]byte, 1201)
	packet[0] = 1
	for range 2 {
		c, err := net.Dial("udp", addr.String())
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		c.SetDeadline(time.Now().Add(2 * time.Second))
		clients = append(clients, c)
		for _, b := range [][]byte{packet[:44], packet, make([]byte, 45), packet[:45]} {
			if _, err = c.Write(b); err != nil {
				t.Fatal(err)
			}
		}
		select {
		case send := <-replies:
			sends = append(sends, send)
		case <-time.After(time.Second):
			t.Fatal("no datagram")
		}
	}
	for i, send := range sends {
		packet[8] = byte(i)
		if send(packet) || send(packet[:44]) || !send(packet[:45]) {
			t.Fatal("invalid write result")
		}
		var buf [45]byte
		if n, err := clients[i].Read(buf[:]); err != nil || n != len(buf) || buf[8] != byte(i) {
			t.Fatal("wrong recipient", err)
		}
	}
	cancel()
	if sends[0](packet[:45]) {
		t.Fatal("send after cancellation")
	}
}
