package main

const (
	open = iota
	blink
	missing
	distant
	multiple
	rightBlink
	leftBlink
)

const (
	window     = 45 // 750 ms at 60 ticks/second
	staleTicks = 15 // Face loss remains independent of the verification window.
	ready      = 4
)

// Both dimensions are in units of 1/1024 of the frame width.
// Use ratios so moving closer does not turn a closed eye into an open one.
//
//go:wasmexport classify
func classify(eyes uint32) int32 {
	right, left := eyes>>24, eyes>>8&255
	if right == 0 {
		if left != 0 {
			return multiple
		}
		return missing
	}
	if min(left, right) < 42 {
		return distant
	}
	rightClosed := (eyes>>16&255)*100 <= 16*right
	leftClosed := (eyes&255)*100 <= 16*left
	switch {
	case rightClosed && leftClosed:
		return blink
	case rightClosed:
		return rightBlink
	case leftClosed:
		return leftBlink
	}
	return open
}

func blinking(status int32) bool {
	return status == blink || status == rightBlink || status == leftBlink
}

// Pack the streak, last edge time and lid state for replay in the browser.
// Require an open baseline and count only complete close -> open edges.
//
//go:wasmexport predict
func predict(state uint32, tick uint32, observation int32) uint32 {
	if blinking(observation) {
		observation = blink
	} else if observation != open {
		return 0
	}
	if state == ready {
		return ready
	}
	count, closed := state&7, state&8 != 0
	if state == 0 && observation == blink {
		return 0
	}
	elapsed := tick - (state >> 4)
	if count == 3 {
		if elapsed > window {
			return ready
		}
		if observation == blink {
			return 0
		}
		return state
	}
	if elapsed > window && (closed || count > 0) {
		state = 0
		if observation == blink && closed {
			return 0
		}
		count, closed = 0, false
	}
	if observation == blink {
		if !closed {
			return tick<<4 | 8 | count
		}
	} else if closed {
		return tick<<4 | (count + 1)
	} else if state == 0 {
		return tick << 4
	}
	return state
}
