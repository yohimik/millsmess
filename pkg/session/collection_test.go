package session

import (
	"encoding/binary"
	"testing"
)

type updates struct{ frame []byte }

func (u *updates) Team(_ TeamID, ordered bool, b []byte) int {
	if !ordered {
		u.frame = b
	}
	return 1
}
func (u *updates) Player(string, bool, []byte) bool { return false }

func TestPredictedCollection(t *testing.T) {
	s := Collection{Version: 1, Size: 2, Reduce: func(a, b []byte) bool { copy(b, a); return a[0] != 255 }}
	var c Cursor
	frame := func(seq uint32, b ...byte) []byte {
		data := binary.BigEndian.AppendUint32([]byte{4}, 1)
		return append(binary.BigEndian.AppendUint32(data, seq), b...)
	}
	for _, raw := range [][]byte{nil, frame(1, 2), frame(0, 1, 1), frame(2, 1, 1)} {
		s.Apply(&c, raw)
	}
	if s.Len() != 0 {
		t.Fatal("applied out of order")
	}
	s.Apply(&c, frame(1, 1, 1))
	s.Apply(&c, frame(1, 1, 1, 2, 2, 255, 1))
	if s.Len() != 2 {
		t.Fatal("replayed input changed state")
	}
	var team updates
	s.Publish(&team, "team")
	if binary.BigEndian.Uint32(team.frame[9:]) != 0 || len(team.frame) != 17 {
		t.Fatal("team must not receive private ack")
	}
	team.frame = nil
	s.Publish(&team, "team")
	if team.frame != nil {
		t.Fatal("resent unchanged data")
	}
	s.Sync(&c, func([]byte) bool { return false })
	if c.sent != 0 {
		t.Fatal("lost update on backpressure")
	}
	accept := func(b []byte) bool { return true }
	s.Sync(&c, accept)
	if c.ack != 3 || c.sent != 4 {
		t.Fatal(c)
	}
	s.Sync(&c, func([]byte) bool { t.Fatal("unchanged state"); return false })
	s.Apply(&c, frame(4, make([]byte, 1120)...))
	var visitor Cursor
	s.Sync(&visitor, accept)
	if visitor.sent != 1120 || visitor.ack != 0 {
		t.Fatal(visitor)
	}
	s.Sync(&visitor, accept)
	if visitor.sent != 1124 {
		t.Fatal(visitor)
	}
	s.Reset(2)
	s.Apply(&c, frame(1, 1, 1))
	s.Sync(&c, accept)
	if s.Len() != 0 || c.through != 0 {
		t.Fatal("replayed previous epoch")
	}
}
