package session

import (
	"bytes"
	"testing"
)

func TestDelta(t *testing.T) {
	base := make([]byte, 150)
	next := bytes.Clone(base)
	copy(next[2:], "abcde")
	next[130] = 7
	for _, before := range [][]byte{nil, base, next} {
		packet := Delta(before, next, 9)
		if got := ApplyDelta(before, packet, 9); !bytes.Equal(got, next) {
			t.Fatal(packet)
		}
	}
	if Delta([]byte{1}, []byte{2}, 1)[0] != 0 {
		t.Fatal("oversized delta")
	}
	if ApplyDelta(base, Delta(base, next, 9), 10) != nil || base[2] != 0 {
		t.Fatal("lost base")
	}
	for _, bad := range [][]byte{nil, {1, 128}, {1, 3, 1}, {1, 255, 255, 1}, {1, 215, 4, 0, 0, 0, 0}} {
		if ApplyDelta(base, bad, 1) != nil {
			t.Fatal(bad)
		}
	}
}
