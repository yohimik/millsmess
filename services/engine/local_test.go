//go:build mme_dev

package engine

import (
	"context"
	"testing"
	"time"

	"github.com/staringfun/millsmess/services/socket"
)

func TestStartAndStop(t *testing.T) {
	testRun := func(ctx context.Context, args []string) error { return run(ctx, args, testGame()) }
	ctx, cancel := context.WithCancel(t.Context())
	if testRun(ctx, []string{"-engines", "0"}) == nil || testRun(ctx, []string{"-engines", "invalid"}) == nil || testRun(ctx, []string{"-listen", "invalid"}) == nil {
		t.Fatal("invalid options accepted")
	}
	cancel()
	if _, err := Local(ctx, testGame(), 1, false, FromEnv(), socket.FromEnv()); err != context.Canceled {
		t.Fatal(err)
	}
	t.Setenv("WS_DRIVER", "unknown")
	if _, err := Local(t.Context(), testGame(), 1, false, FromEnv(), socket.FromEnv()); err == nil {
		t.Fatal("invalid driver")
	}
	t.Setenv("WS_DRIVER", "coder")
	live, stop := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer stop()
	check(t, testRun(live, []string{"-listen", "127.0.0.1:0", "-video"}))
	t.Setenv("MILLSMESS_ENGINE_MAX_SESSIONS", "0")
	if _, err := Local(t.Context(), testGame(), 1, false, FromEnv(), socket.FromEnv()); err == nil {
		t.Fatal("bad limit")
	}
}
