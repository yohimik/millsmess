//go:build tinygo

package main

import "github.com/staringfun/millsmess/examples/arena/game"

func main() {}

//go:wasmexport step
func step(x, y, tx, ty int32) uint32 {
	a, b := game.Step(int(x), int(y), int(tx), int(ty))
	return uint32(a)<<16 | uint32(b)
}

//go:wasmexport hit
func hit(x, y, sx, sy int32) int32 {
	if game.Hit(int(x), int(y), int(sx), int(sy)) {
		return 1
	}
	return 0
}

//go:wasmexport star
func star(i int32) uint32 {
	s := game.Star(int(i))
	return uint32(s[0])<<16 | uint32(s[1])
}
