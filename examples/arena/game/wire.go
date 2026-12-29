//go:build !tinygo

package game

import "encoding/binary"

// Coordinates have ten bits per axis. Keep the two frequently changing low
// bytes adjacent so most moves need only one short delta run.
func Point(x, y int) []byte {
	return []byte{byte(x), byte(y), byte(x>>8 | (y>>8)<<2)}
}
func XY(p []byte) (int, int) { return int(p[0]) | int(p[2]&3)<<8, int(p[1]) | int(p[2]>>2&3)<<8 }

type Pilot struct {
	ID, Camera        string
	Seat, X, Y, Score int
}
type Board struct {
	Players []Pilot
	Stars   [][2]int
	Node    string
}

// Pack groups positions before the less frequently changed roster and scores.
func Pack(b Board) []byte {
	out := make([]byte, 48, 384)
	for _, p := range b.Players {
		copy(out[p.Seat*3:], Point(p.X, p.Y))
	}
	for i, s := range b.Stars {
		copy(out[18+i*3:], Point(s[0], s[1]))
	}
	str := func(s string) { out = append(out, byte(len(s))); out = append(out, s...) }
	str(b.Node)
	for _, p := range b.Players {
		out = append(out, byte(p.Seat))
		str(p.ID)
		str(p.Camera)
		out = binary.AppendUvarint(out, uint64(p.Score))
	}
	return out
}

func Unpack(data []byte) (Board, bool) {
	var b Board
	if len(data) < 49 {
		return b, false
	}
	for i := 18; i < 48; i += 3 {
		x, y := XY(data[i:])
		b.Stars = append(b.Stars, [2]int{x, y})
	}
	rest := data[48:]
	str := func() (string, bool) {
		if len(rest) == 0 || int(rest[0]) >= len(rest) {
			return "", false
		}
		n := int(rest[0]) + 1
		s := string(rest[1:n])
		rest = rest[n:]
		return s, true
	}
	var ok bool
	if b.Node, ok = str(); !ok {
		return b, false
	}
	for len(rest) > 0 {
		p := Pilot{Seat: int(rest[0])}
		if p.Seat >= 6 {
			return b, false
		}
		rest = rest[1:]
		p.X, p.Y = XY(data[p.Seat*3:])
		id, a := str()
		camera, c := str()
		score, n := binary.Uvarint(rest)
		if !a || !c || n <= 0 {
			return b, false
		}
		p.ID, p.Camera, p.Score = id, camera, int(score)
		rest = rest[n:]
		b.Players = append(b.Players, p)
	}
	return b, true
}
