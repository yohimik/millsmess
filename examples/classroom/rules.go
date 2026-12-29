package main

// Marker input is a color and width followed by two normalized points.
// Both the authoritative session and TinyGo module snap to the same grid.
//
//go:wasmexport step
func step(style, point uint32) uint32 {
	if width := style & 255; width == 0 || width > 32 {
		return ^uint32(0)
	}
	x := ((point>>16)*1600 + 32767) / 65535
	y := ((point&65535)*1000 + 32767) / 65535
	return x<<16 | y
}
