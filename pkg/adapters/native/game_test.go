package native

import "testing"

func TestGameRecords(t *testing.T) {
	key := make([]byte, 32)
	client, server := NewRecords(key, "udp", true), NewRecords(key, "udp", false)
	frame := client.Seal([]byte("input"))
	bad := append([]byte(nil), frame...)
	bad[len(bad)-1] ^= 1
	if server.Open(nil) != nil || server.Open(bad) != nil || client.Open(frame) != nil || NewRecords(key, "tcp", false).Open(frame) != nil {
		t.Fatal("accepted invalid packet")
	}
	if string(server.Open(frame)) != "input" || server.Open(frame) != nil || string(client.Open(server.Seal([]byte("state")))) != "state" {
		t.Fatal("delivery or replay")
	}
	if _, err := (Native{}).ListenGame(t.Context(), "invalid", nil); err == nil {
		t.Fatal("invalid address")
	}
}
