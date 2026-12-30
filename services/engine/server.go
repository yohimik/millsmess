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
	"time"

	"github.com/yohimik/kit/pkg/config"
	"github.com/yohimik/millsmess/pkg/adapters/dgrrws"
	"github.com/yohimik/millsmess/pkg/adapters/gce"
	"github.com/yohimik/millsmess/pkg/adapters/pion"
	c "github.com/yohimik/millsmess/pkg/contracts"
	"github.com/yohimik/millsmess/pkg/ports"
	"github.com/yohimik/millsmess/pkg/queue"
	"github.com/yohimik/millsmess/pkg/server"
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

type Config struct {
	Mode, RecordingFile             string
	Recording                       RecordingConfig
	Fleet                           FleetConfig
	Power                           Power
	Hooks                           []RegisterHooks
	Zone                            string
	TCP, UDP                        ports.GameListener
	NativeAddr, NativePublic        string
	ICEAddr, ICEIP                  string
	Region, WSDriver, CapacityClass string
	MaxSessions                     int
	Backends                        BackendConfig
}

func FromEnv() Config {
	var cfg Config
	cfg.Backends.QueueConfig = queue.FromEnv()
	server.MustBindEnv(config.Fields{
		"millsmess_mode":                     config.String(&cfg.Mode),
		"millsmess_recording_config":         config.String(&cfg.RecordingFile),
		"millsmess_game_addr":                config.String(&cfg.NativeAddr),
		"millsmess_game_public":              config.String(&cfg.NativePublic),
		"engine_zone":                        config.String(&cfg.Zone),
		"millsmess_ice_addr":                 config.String(&cfg.ICEAddr),
		"millsmess_ice_ip":                   config.String(&cfg.ICEIP),
		"region":                             config.String(&cfg.Region),
		"ws_driver":                          config.String(&cfg.WSDriver),
		"millsmess_placement_capacity_class": config.String(&cfg.CapacityClass),
		"redis_addr":                         config.String(&cfg.Backends.Redis),
		"millsmess_engine_max_sessions":      server.PositiveLimit(&cfg.MaxSessions),
	})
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
	relay.Audio, relay.Video = cfg.Recording.Audio, cfg.Recording.Video
	return relay, nil
}

func NewServer(ctx context.Context, module sessionengine.Module, cfg Config) (*server.Server, error) {
	if err := module.Describe().Validate(); err != nil {
		return nil, err
	}
	if err := cfg.readRecording(); err != nil {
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
	ws, err := dgrrws.New(cfg.WSDriver, false)
	if err != nil {
		return nil, err
	}
	s := server.New(ctx)
	slot := max(1, cfg.Fleet.Node)
	cfg.Backends.QueueConfig.Node = slot
	inbox := cfg.Backends.QueueConfig.Topic(region)
	var b Backends
	group := cfg.Power
	n := newPool(module, nil).newWorker(c.EngineID(region+"-"+strconv.Itoa(slot)), limit)
	n.region = c.RegionID(region)
	n.open = func(ctx context.Context) error {
		if err := cfg.openRecording(ctx, s, n.pool); err != nil {
			return err
		}
		var err error
		if group == nil && cfg.Zone != "" {
			group, err = gce.New(ctx, cfg.Backends.QueueConfig.Project, cfg.Zone, cfg.Backends.QueueConfig.Group(region))
			if err != nil {
				return err
			}
		}
		if group != nil {
			check, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			if err := group.CheckRunning(check); err != nil {
				return err
			}
		}
		if cfg.Fleet.Count > 1 {
			if err := n.configureFleet(ctx, cfg); err != nil {
				return err
			}
		}
		b, err = cfg.Backends.Open(s, inbox)
		if err != nil {
			return err
		}
		if err = b.Repositories.Ping(ctx); err != nil {
			return err
		}
		n.placements, n.admissions = b.Repositories, b.Repositories
		if cfg.ICEAddr != "" || module.Describe().Encoding() == "binary" {
			n.media, err = cfg.openMedia(s)
			if err != nil {
				return err
			}
		}
		if cfg.NativeAddr != "" {
			if err := n.listenGame(ctx, cfg); err != nil {
				return err
			}
		}
		return nil
	}
	var stopped atomic.Bool
	register := func(svc *Service) {
		svc.BindChannel(inbox, "EngineInbox")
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
				if err := svc.consumeInbox(ctx, inbox, b.Queue); err != nil && ctx.Err() == nil {
					log.Printf("engine inbox stopped: %v", err)
				}
			})
			return ctx, nil
		})
	}
	svc, err := NewDefault(s.Context, n, register)
	if err != nil {
		s.Close()
		return nil, err
	}
	s.HTTPRouter = svc.HTTP
	s.Manage(svc)
	s.HandleFunc("GET /session", func(out http.ResponseWriter, r *http.Request) {
		ws.Accept(s.Context, func(ctx context.Context, conn ports.Stream) { n.link(ctx, svc, r, conn) })(out, r)
	})
	// Only this Engine can consume its regional handoffs.
	s.HandleFunc("GET /"+region+"/capacity", func(out http.ResponseWriter, r *http.Request) {
		n.mu.Lock()
		draining := n.draining
		n.mu.Unlock()
		if draining || stopped.Load() || b.Repositories.Ping(r.Context()) != nil {
			out.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		out.Header().Set("X-Mme-Pressure", strconv.Itoa(int(n.pressure.Load())))
		_, _ = out.Write([]byte(strconv.Itoa(limit)))
	})
	s.HandleFunc("POST /"+region+"/placements/{message}", func(out http.ResponseWriter, r *http.Request) {
		if stopped.Load() || b.Repositories.WaitPlaced(r.Context(), c.MessageID(r.PathValue("message"))) != nil {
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
		out.Header().Set("X-Mme-Pressure", strconv.Itoa(int(n.pressure.Load())))
		if !n.occupied() {
			out.WriteHeader(http.StatusNoContent)
		}
	})
	s.Health(func(ctx context.Context) bool { return !stopped.Load() && b.Ready(ctx) })
	return s.Ready()
}
