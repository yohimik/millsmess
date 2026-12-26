package engine

import (
	"context"
	"net"
	"testing"

	"github.com/staringfun/millsmess/pkg/ports"
)

type testListener struct{ ctx context.Context }

func (l *testListener) Run(ctx context.Context, receive ports.FrameHandler, addresses ...string) error {
	l.ctx = ctx
	receive(nil, 0, []byte(addresses[0]))
	return nil
}

func TestNativeListenerUsesEngineLifetime(t *testing.T) {
	s, err := New(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	listener := &testListener{}
	var got string
	err = s.ListenNative(listener, func(_ net.Addr, _ byte, frame []byte) []byte { got = string(frame); return nil }, "tcp://localhost:9000")
	s.Stop()
	if err != nil || got != "tcp://localhost:9000" || listener.ctx.Err() != context.Canceled {
		t.Fatal(got, err)
	}
}
