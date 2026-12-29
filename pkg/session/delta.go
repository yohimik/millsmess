package session

import (
	"bytes"
	"encoding/binary"
)

// Delta encodes the distance to the previous transmitted tick, then changed
// runs. A zero distance replaces the entire view. Each run packs its skip and
// length (1..4) into one varint, so a single changed byte costs two bytes.
func Delta(previous, view []byte, distance uint32) []byte {
	if len(previous) == len(view) && distance != 0 {
		out := binary.AppendUvarint(nil, uint64(distance))
		end := 0
		for i := 0; i < len(view); {
			if previous[i] == view[i] {
				i++
				continue
			}
			start := i
			for i < len(view) && i-start < 4 && previous[i] != view[i] {
				i++
			}
			out = binary.AppendUvarint(out, uint64((start-end)<<2|(i-start-1)))
			out = append(out, view[start:i]...)
			end = i
		}
		if len(out) <= len(view) {
			return out
		}
	}
	return append([]byte{0}, view...)
}

// ApplyDelta returns nil for a missing base or malformed update. The caller
// keeps its last accepted tick and requests a baseline on that same path.
func ApplyDelta(previous, packet []byte, distance uint32) []byte {
	base, n := binary.Uvarint(packet)
	if n <= 0 {
		return nil
	}
	packet = packet[n:]
	if base == 0 {
		return bytes.Clone(packet)
	}
	if base != uint64(distance) || len(previous) == 0 {
		return nil
	}
	view := bytes.Clone(previous)
	pos := 0
	for len(packet) > 0 {
		v, n := binary.Uvarint(packet)
		if n <= 0 || v>>2 > uint64(len(view)) {
			return nil
		}
		packet = packet[n:]
		pos += int(v >> 2)
		size := int(v&3) + 1
		if len(packet) < size || pos+size > len(view) {
			return nil
		}
		copy(view[pos:], packet[:size])
		packet = packet[size:]
		pos += size
	}
	return view
}
