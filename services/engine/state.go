package engine

import (
	"bytes"
	"context"

	"github.com/yohimik/millsmess/pkg/ports"
)

// A baseline belongs to exactly one ordered channel. The game supplies its
// immutable, fixed-width view. 0xff is reserved for a requested baseline.
type stateStream struct {
	channel  ports.StateChannel
	revision uint64
	baseline []byte
	queue    chan []byte
	stop     context.CancelFunc
}

func newStateStream(parent context.Context, channel ports.StateChannel) *stateStream {
	ctx, stop := context.WithCancel(parent)
	s := &stateStream{channel: channel, queue: make(chan []byte, 1), stop: stop}
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case view := <-s.queue:
				s.send(view)
			}
		}
	}()
	return s
}

// Never block a tick on a slow client. A later view includes every unsent change.
func (s *stateStream) offer(view []byte) {
	select {
	case s.queue <- view:
	default:
	}
}

func (s *stateStream) send(view []byte) {
	revision := s.channel.StateRevision()
	if revision == 0 || len(view) == 0 || len(view) > 255 {
		return
	}
	var packet []byte
	if revision != s.revision {
		packet = append([]byte{0xff}, view...)
	} else {
		if len(view) != len(s.baseline) || bytes.Equal(view, s.baseline) {
			return
		}
		for index, value := range view {
			if value != s.baseline[index] {
				packet = append(packet, byte(index), value)
			}
		}
	}
	if s.channel.SendState(packet) {
		s.baseline = view
		s.revision = revision
	}
}
