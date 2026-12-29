package game

import (
	"bytes"
	"reflect"
	"testing"
)

func TestPacked(t *testing.T) {
	b := Board{Node: "eu-1", Players: []Pilot{{Seat: 5, ID: "A", Camera: "C", Score: 300, X: 940, Y: 520}}, Stars: make([][2]int, 10)}
	data := Pack(b)
	if out, ok := Unpack(data); !ok || !reflect.DeepEqual(out, b) {
		t.Fatal(out)
	}
	for _, bad := range [][]byte{nil, bytes.Repeat([]byte{255}, 49), data[:len(data)-1], append(make([]byte, 49), 6)} {
		if _, ok := Unpack(bad); ok {
			t.Fatal("bad view")
		}
	}
}
