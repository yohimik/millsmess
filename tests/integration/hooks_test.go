package integration_test

import (
	"context"
	"errors"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yohimik/millsmess/pkg/bus"
	c "github.com/yohimik/millsmess/pkg/contracts"
	"github.com/yohimik/millsmess/pkg/ports"
	"github.com/yohimik/millsmess/pkg/queue"
	"github.com/yohimik/millsmess/pkg/server"
	"github.com/yohimik/millsmess/services/engine"
	"github.com/yohimik/millsmess/services/inspector"
	"github.com/yohimik/millsmess/services/socket"
)

func TestStaticServiceMiddleware(t *testing.T) {
	type key struct{}
	var calls []string
	rejected := errors.New("rejected")
	s, err := socket.NewDefault(t.Context(), nil, func(s *socket.Service) {
		s.BeforeStart(func(ctx context.Context) (context.Context, error) {
			calls = append(calls, "start")
			return context.WithValue(ctx, key{}, "started"), nil
		})
		s.OnStart(func(ctx context.Context) (context.Context, error) {
			calls = append(calls, ctx.Value(key{}).(string))
			return ctx, nil
		})
		s.AfterStart(func(ctx context.Context) (context.Context, error) { calls = append(calls, "ready"); return ctx, nil })
		s.AfterSoftStop(func(ctx context.Context) (context.Context, error) {
			calls = append(calls, "soft done")
			return ctx, ctx.Err()
		})
		s.AfterHardStop(func(ctx context.Context) (context.Context, error) {
			calls = append(calls, "hard done")
			return ctx, ctx.Err()
		})
		s.Connect.Use(func(ctx context.Context, m *c.Connect) (context.Context, error) {
			return context.WithValue(ctx, key{}, m.Data.Token), nil
		})
		s.SubscribeConnect(func(ctx context.Context, _ *c.Connect) error {
			calls = append(calls, ctx.Value(key{}).(string))
			return rejected
		})
		s.SubscribeConnect(func(context.Context, *c.Connect) error { t.Fatal("ran after error"); return nil })
		s.BeforeSoftStop(func(ctx context.Context) (context.Context, error) { calls = append(calls, "soft"); return ctx, nil })
		s.BeforeHardStop(func(ctx context.Context) (context.Context, error) { calls = append(calls, "hard"); return ctx, nil })
		s.OnClose(func() { calls = append(calls, "cleanup") })
	})
	check(t, err)
	defer s.HardStop()
	check(t, s.Start())
	if s.OnClose(func() {}) || s.OnStart(func(ctx context.Context) (context.Context, error) { return ctx, nil }) ||
		s.Outbound.SubscribePresenceChanged(func(context.Context, *c.PresenceChanged) error { return nil }) {
		t.Fatal("late registration succeeded")
	}
	if err := s.Connect.Publish(t.Context(), &c.Connect{Data: c.ConnectData{Token: "middleware"}}); err != rejected {
		t.Fatal(err)
	}
	for range 2 {
		check(t, s.SoftStop())
		check(t, s.HardStop())
	}
	if !slices.Equal(calls, []string{"start", "started", "ready", "middleware", "soft", "cleanup", "soft done", "hard", "hard done"}) {
		t.Fatal(calls)
	}
	if _, err := s.Admit(t.Context(), bus.Client{}); err != context.Canceled {
		t.Fatal(err)
	}
}

func TestBlockedSoftShutdown(t *testing.T) {
	host := server.New(t.Context())
	var forced atomic.Int32
	entered := make(chan struct{})
	s, err := inspector.NewDefault(host.Context, nil, func(s *inspector.Service) {
		s.BeforeSoftStop(func(ctx context.Context) (context.Context, error) {
			close(entered)
			<-ctx.Done()
			return ctx, nil
		})
		s.BeforeHardStop(func(ctx context.Context) (context.Context, error) { forced.Add(1); return ctx, nil })
	})
	check(t, err)
	host.Manage(s)
	check(t, host.Start())
	defer host.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	stopped := make(chan error, 1)
	go func() { stopped <- host.Shutdown(ctx) }()
	<-entered
	cancel()
	select {
	case err := <-stopped:
		if !errors.Is(err, context.Canceled) || forced.Load() != 1 {
			t.Fatal(err, forced.Load())
		}
	case <-time.After(2 * time.Second):
		t.Fatal("blocked soft hook prevented forced shutdown")
	}
}

type unavailableRepositories struct{ ports.EngineRepositories }

func (u unavailableRepositories) Ping(context.Context) error { return context.DeadlineExceeded }

func TestRepositoryStartupFailure(t *testing.T) {
	var ready, closed bool
	cfg := engine.Config{Region: "us", Backends: engine.BackendConfig{
		QueueConfig: queue.Config{Kafka: "localhost:9092"}, Repositories: unavailableRepositories{},
	}, Hooks: []engine.RegisterHooks{func(s *engine.Service) {
		s.AfterStart(func(ctx context.Context) (context.Context, error) { ready = true; return ctx, nil })
		s.OnClose(func() { closed = true })
	}}}
	s, err := engine.NewServer(t.Context(), testGame(), cfg)
	if s != nil || err != context.DeadlineExceeded || ready || !closed {
		t.Fatal(s, err, ready, closed)
	}
}

func TestStartupRollback(t *testing.T) {
	broken := errors.New("startup")
	var calls []string
	s, err := engine.NewDefault(t.Context(), nil, func(s *engine.Service) {
		s.OnClose(func() { calls = append(calls, "first") })
		s.OnClose(func() { calls = append(calls, "second") })
		s.OnStart(func(ctx context.Context) (context.Context, error) { return ctx, broken })
		s.BeforeHardStop(func(ctx context.Context) (context.Context, error) { calls = append(calls, "hard"); return ctx, nil })
	})
	check(t, err)
	if err = s.Start(); err != broken || !slices.Equal(calls, []string{"hard", "second", "first"}) {
		t.Fatal(s, err, calls)
	}
}

func TestClientHooksAreInstanceLocal(t *testing.T) {
	type key struct{}
	id := bus.Client{ConnectionID: "connection", PlayerID: "player"}
	first, err := inspector.NewDefault(t.Context(), nil, func(s *inspector.Service) {
		s.OnClient(func(ctx context.Context, client bus.Client) (context.Context, error) {
			return context.WithValue(ctx, key{}, client), nil
		})
		s.OnClient(func(ctx context.Context, client bus.Client) (context.Context, error) {
			if ctx.Value(key{}) != id || client != id {
				t.Fatal("wrong client")
			}
			return ctx, context.Canceled
		})
	})
	check(t, err)
	defer first.HardStop()
	second, err := inspector.New(t.Context())
	check(t, err)
	defer second.HardStop()
	if _, err := first.Admit(t.Context(), id); err != context.Canceled {
		t.Fatal(err)
	}
	ctx, err := second.Admit(t.Context(), id)
	if ctx.Value(key{}) != nil || err != nil {
		t.Fatal("leaked middleware", err)
	}
}
