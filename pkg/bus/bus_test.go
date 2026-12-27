package bus_test

import (
	"context"
	"errors"
	"testing"

	"github.com/yohimik/millsmess/pkg/bus"
)

func TestInvalidDecode(t *testing.T) {
	if bus.Decoded(errors.New("decode"), nil) != bus.ErrPayload {
		t.Fatal("decode error")
	}
}

func TestCancelledBeforeStartup(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	r, err := bus.New(ctx, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Stop()
	var started, forced bool
	r.OnStart(func(ctx context.Context) (context.Context, error) { started = true; return ctx, nil })
	r.OnHardShutdown(func(ctx context.Context) (context.Context, error) { forced = true; return ctx, nil })
	request, stop := context.WithCancel(ctx)
	stop()
	if _, err := r.Admit(request, bus.Client{}); err != context.Canceled {
		t.Fatal(err)
	}
	cancel()
	if err := r.Start(); err != context.Canceled || started || !forced {
		t.Fatal(err, started, forced)
	}
}
