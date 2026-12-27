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
	"sync"
	"sync/atomic"

	"github.com/yohimik/millsmess/internal/backends"
	"github.com/yohimik/millsmess/internal/server"
	"github.com/yohimik/millsmess/internal/transport"
	"github.com/yohimik/millsmess/pkg/adapters/gce"
	"github.com/yohimik/millsmess/pkg/adapters/pion"
	"github.com/yohimik/millsmess/pkg/ports"
	"github.com/yohimik/millsmess/pkg/session"
	"github.com/yohimik/millsmess/pkg/sessionengine"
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
	start := configure(flags, context.WithoutCancel(ctx), module)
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
	Hooks                           []RegisterHooks
	Zone                            string
	ICEAddr, ICEIP                  string
	Region, WSDriver, CapacityClass string
	MaxSessions                     int
	Backends                        BackendConfig
}

func FromEnv() Config {
	cfg := Config{Zone: os.Getenv("ENGINE_ZONE"), ICEAddr: os.Getenv("MILLSMESS_ICE_ADDR"), ICEIP: os.Getenv("MILLSMESS_ICE_IP"), Region: os.Getenv("REGION"), WSDriver: os.Getenv("WS_DRIVER"), CapacityClass: os.Getenv("MILLSMESS_PLACEMENT_CAPACITY_CLASS"), Backends: backends.FromEnv()}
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

func (cfg Config) openMedia(s *server.Server) (ports.Media, error) {
	addr := cfg.ICEAddr
	if addr == "" {
		addr = ":42000"
	}
	relay, closer, err := pion.Listen(addr, cfg.ICEIP)
	if err != nil {
		return nil, err
	}
	s.OnClose(func() { _ = closer.Close() })
	return relay, nil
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
	ws, err := transport.WebSocket(cfg.WSDriver, false)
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
	var media ports.Media
	if cfg.ICEAddr != "" || module.Describe().Encoding() == "binary" {
		media, err = cfg.openMedia(s)
		if err != nil {
			s.Close()
			return nil, err
		}
	}
	n := newPool(module, media).newWorker(id, limit)
	n.region, n.placements, n.admissions = region, b.Repositories, b.Repositories
	var group power
	if cfg.Zone != "" {
		group, err = gce.New(s.Context, cfg.Backends.Project, cfg.Zone, "stare-"+region)
		if err != nil {
			s.Close()
			return nil, err
		}
	}
	var stopped atomic.Bool
	register := func(svc *Service) {
		svc.OnStart(func(ctx context.Context) (context.Context, error) { return ctx, b.Repositories.Ping(ctx) })
		n.register(svc)
		for _, bind := range cfg.Hooks {
			bind(svc)
		}
		var workers sync.WaitGroup
		svc.OnClose(workers.Wait)
		svc.OnStart(func(ctx context.Context) (context.Context, error) {
			if group != nil {
				workers.Go(func() { n.manageIdle(ctx, group) })
			}
			workers.Go(func() {
				defer stopped.Store(true)
				if err := svc.ConsumeInbox(ctx, b.Queue); err != nil && ctx.Err() == nil {
					log.Printf("engine inbox stopped: %v", err)
				}
			})
			return ctx, nil
		})
	}
	svc, err := New(s.Context, n, register)
	if err != nil {
		s.Close()
		return nil, err
	}
	s.Manage(svc)
	s.HandleFunc("GET /session", func(out http.ResponseWriter, r *http.Request) {
		ws.Accept(s.Context, func(ctx context.Context, conn ports.Stream) { n.link(ctx, svc, r, conn) })(out, r)
	})
	// Only this Engine can consume its regional handoffs.
	s.HandleFunc("GET /"+region+"/capacity", func(out http.ResponseWriter, r *http.Request) {
		if stopped.Load() || b.Repositories.Ping(r.Context()) != nil {
			out.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = out.Write([]byte(strconv.Itoa(limit)))
	})
	s.HandleFunc("POST /"+region+"/placements/{message}", func(out http.ResponseWriter, r *http.Request) {
		if stopped.Load() || b.Repositories.WaitPlaced(r.Context(), r.PathValue("message")) != nil {
			out.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		out.WriteHeader(http.StatusNoContent)
	})
	// Private regional readiness and occupancy for the idle power controller.
	s.HandleFunc("GET /occupancy", func(out http.ResponseWriter, r *http.Request) {
		n.mu.Lock()
		defer n.mu.Unlock()
		if stopped.Load() || n.draining {
			out.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		if !n.occupied() {
			out.WriteHeader(http.StatusNoContent)
		}
	})
	s.Health(func(ctx context.Context) bool { return !stopped.Load() && b.Ready(ctx) })
	return s, nil
}
