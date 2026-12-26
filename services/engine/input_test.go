package engine

import (
	"context"
	"github.com/yohimik/millsmess/pkg/session"
	"testing"
)

func TestMediaInput(t *testing.T) {
	r := &room{game: testGame().NewRunner()}
	p := &peer{room: r, player: &participant{Camera: "a"}}
	r.game.Join(session.Player{Seat: 0})
	ctx, cancel := context.WithCancel(t.Context())
	recv := p.receiver(ctx, "a")
	recv(nil)
	recv([]byte{0, 0, 0, 9, 1})
	recv([]byte{0, 0, 0, 5, 2})
	p.player.Camera = "b"
	recv([]byte{0, 0, 0, 10, 3})
	cancel()
	p.player.Camera = "a"
	recv([]byte{0, 0, 0, 11, 4})
	if r.game.Sequence(0) != 9 {
		t.Fatal("stale publisher")
	}
}
