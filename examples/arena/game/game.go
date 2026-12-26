// Package game contains Star Skiff rules shared by native and WebAssembly builds.
package game

import "math"

func Target(x, y int) (int, int) { return min(940, max(20, x)), min(520, max(20, y)) }

func Step(x, y, tx, ty int) (int, int) {
	tx, ty = Target(tx, ty)
	dx, dy := float64(tx-x), float64(ty-y)
	k := 8 / math.Max(8, math.Sqrt(dx*dx+dy*dy))
	return x + int(math.Round(dx*k)), y + int(math.Round(dy*k))
}
func Hit(x, y, sx, sy int) bool { return (sx-x)*(sx-x)+(sy-y)*(sy-y) < 25*25 }
func Star(i int) [2]int64 {
	n := int64(i)
	return [2]int64{50 + (n*353+109)%860, 48 + (n*n*31+73*n+81)%444}
}
