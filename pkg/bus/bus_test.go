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
	defer r.HardStop()
	var started, forced bool
	r.OnStart(func(ctx context.Context) (context.Context, error) { started = true; return ctx, nil })
	r.BeforeHardStop(func(ctx context.Context) (context.Context, error) { forced = true; return ctx, nil })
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

func TestQueueIsolationAndHardStopFailure(t *testing.T) {
	ctx := t.Context()
	r, err := bus.New(ctx, "test")
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	handle := func(_ context.Context, d bus.Delivery) error { calls++; return nil }
	if r.MessagingPool.Subscribe("", handle) || r.MessagingPool.Subscribe("a", nil) || !r.MessagingPool.Subscribe("a", handle) || !r.MessagingPool.Subscribe("a", handle) {
		t.Fatal("subscriptions")
	}
	rejected := errors.New("rejected")
	r.BeforeHardStop(func(context.Context) (context.Context, error) { return nil, rejected })
	r.AfterHardStop(func(ctx context.Context) (context.Context, error) { calls++; return ctx, nil })
	r.OnClose(func() { calls++ })
	if err = r.Start(); err != nil {
		t.Fatal(err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if r.Receive(cancelled, "svc", "a", nil) != context.Canceled || r.Receive(ctx, "svc", "b", nil) != bus.ErrRoute || r.Receive(ctx, "svc", "a", nil) != nil || calls != 2 {
		t.Fatal(calls)
	}
	if !errors.Is(r.HardStop(), rejected) || r.SoftStop() != context.Canceled || r.Receive(ctx, "svc", "a", nil) != context.Canceled || calls != 4 {
		t.Fatal(calls)
	}
}

func TestStopBeforeStart(t *testing.T) {
	r, err := bus.New(t.Context(), "test")
	if err != nil {
		t.Fatal(err)
	}
	if r.HardStop() != nil || r.Start() != context.Canceled {
		t.Fatal("started closed receiver")
	}
}

func TestHardStopInterruptsStart(t *testing.T) {
	r, err := bus.New(t.Context(), "test")
	if err != nil {
		t.Fatal(err)
	}
	waiting := make(chan struct{})
	done := make(chan error, 1)
	var initialized, cleaned bool
	r.OnStart(func(ctx context.Context) (context.Context, error) {
		close(waiting)
		<-ctx.Done()
		initialized = true
		return ctx, nil
	})
	r.AfterStart(func(ctx context.Context) (context.Context, error) { t.Error("ready after hard stop"); return ctx, nil })
	r.OnClose(func() { cleaned = initialized })
	go func() { done <- r.Start() }()
	<-waiting
	if err := r.HardStop(); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != context.Canceled || !cleaned {
		t.Fatal(err, cleaned)
	}
}

func TestSoftStopRefused(t *testing.T) {
	r, err := bus.New(t.Context(), "test")
	if err != nil {
		t.Fatal(err)
	}
	r.BeforeSoftStop(func(ctx context.Context) (context.Context, error) { return ctx, context.DeadlineExceeded })
	if r.Start() != nil || r.SoftStop() != context.DeadlineExceeded || r.HardStop() != nil || r.Start() != context.Canceled {
		t.Fatal("failed to escalate")
	}
}
