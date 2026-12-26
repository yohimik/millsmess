package engine

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"log"
	"net/http"
	"os"
	"strconv"
	"sync/atomic"

	"github.com/staringfun/millsmess/internal/backends"
	"github.com/staringfun/millsmess/internal/server"
	"github.com/staringfun/millsmess/internal/transport"
	"github.com/staringfun/millsmess/pkg/ports"
	"github.com/staringfun/millsmess/pkg/session"
	"github.com/staringfun/millsmess/pkg/sessionengine"
)

// Register binds the native game to Engine without constructing a session.
func Register(profile session.Profile, factory func() session.Session) sessionengine.Module {
	return sessionengine.Register(profile, factory)
}

func Main(module sessionengine.Module) {
	server.Main(func(ctx context.Context, args []string) error { return run(ctx, args, module) })
}

func run(ctx context.Context, args []string, module sessionengine.Module) error {
	flags := flag.NewFlagSet("engine", flag.ContinueOnError)
	export := flags.String("export-profile", "", "write the registered game profile and exit")
	start := configure(flags, ctx, module)
	return server.Run(ctx, args, flags, func() (*server.Server, error) {
		profile := module.Describe()
		if err := profile.Validate(); err != nil {
			return nil, err
		}
		if *export != "" {
			data, _ := json.MarshalIndent(profile, "", "  ")
			return nil, os.WriteFile(*export, append(data, '\n'), 0644)
		}
		return start()
	})
}

type BackendConfig = backends.Config
type Config struct {
	Region, WSDriver, CapacityClass string
	MaxSessions                     int
	Backends                        BackendConfig
}

func FromEnv() Config {
	cfg := Config{Region: os.Getenv("REGION"), WSDriver: os.Getenv("WS_DRIVER"), CapacityClass: os.Getenv("MILLSMESS_PLACEMENT_CAPACITY_CLASS"), Backends: backends.FromEnv()}
	if raw, set := os.LookupEnv("MILLSMESS_ENGINE_MAX_SESSIONS"); set {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 {
			n = -1
		}
		cfg.MaxSessions = n
	}
	return cfg
}

// Each Engine declares its own ceiling. A class limit remains a hard upper bound.
func (cfg Config) sessionLimit() (int, error) {
	ceiling := 64
	switch cfg.CapacityClass {
	case "", "small":
	case "medium":
		ceiling = 256
	case "large":
		ceiling = 0
	default:
		return 0, errors.New("invalid capacity class")
	}
	n := cfg.MaxSessions
	if n == 0 && ceiling > 0 {
		return ceiling, nil
	}
	if n < 1 || ceiling > 0 && n > ceiling {
		return 0, errors.New("MILLSMESS_ENGINE_MAX_SESSIONS must be positive and within the class limit")
	}
	return n, nil
}

func NewServer(ctx context.Context, module sessionengine.Module, cfg Config) (*server.Server, error) {
	if err := module.Describe().Validate(); err != nil {
		return nil, err
	}
	region := cfg.Region
	if region != "us" && region != "eu" {
		return nil, errors.New("invalid REGION")
	}
	limit, err := cfg.sessionLimit()
	if err != nil {
		return nil, err
	}
	ws, err := transport.WebSocket(cfg.WSDriver)
	if err != nil {
		return nil, err
	}
	s := server.New(ctx)
	b, err := cfg.Backends.Open(s, backends.Topic(region))
	if err != nil {
		s.Close()
		return nil, err
	}
	id := region + "-1"
	worker := sessionengine.NewPool(module, nil).NewWorker(id, limit)
	n := &node{id: id, region: region, runner: worker, profile: module.Describe(), store: b.Store}
	svc, err := New(s.Context, n)
	if err != nil {
		s.Close()
		return nil, err
	}
	s.OnClose(svc.Stop)
	if err = b.Store.RegisterLimit(s.Context, id, limit); err != nil {
		s.Close()
		return nil, err
	}
	go worker.Run(svc.Context())
	var stopped atomic.Bool
	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := svc.ConsumeInbox(s.Context, b.Queue); err != nil && s.Context.Err() == nil {
			log.Printf("engine inbox stopped: %v", err)
		}
		stopped.Store(true)
	}()
	s.OnClose(func() { <-done })
	s.HandleFunc("GET /session", func(out http.ResponseWriter, r *http.Request) {
		ws.Accept(s.Context, func(ctx context.Context, conn ports.Stream) { n.link(ctx, svc, r, conn) })(out, r)
	})
	s.Health(func(ctx context.Context) bool { return !stopped.Load() && b.Ready(ctx) })
	return s, nil
}
