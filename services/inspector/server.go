package inspector

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"net/http"
	"os"
	"time"

	"github.com/yohimik/millsmess/pkg/adapters/gce"
	placementclient "github.com/yohimik/millsmess/pkg/adapters/placement"
	c "github.com/yohimik/millsmess/pkg/contracts"
	"github.com/yohimik/millsmess/pkg/ports"
	"github.com/yohimik/millsmess/pkg/queue"
	"github.com/yohimik/millsmess/pkg/server"
	"github.com/yohimik/millsmess/pkg/session"
)

func Main() { server.Main(run) }

func run(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("inspector", flag.ContinueOnError)
	file := flags.String("profile", "profile.json", "game profile")
	return server.Run(ctx, args, flags, func() (*server.Server, error) {
		data := []byte(os.Getenv("MILLSMESS_PROFILE"))
		var err error
		if len(data) == 0 {
			data, err = os.ReadFile(*file)
			if err != nil {
				return nil, err
			}
		}
		var profile session.Profile
		if err = json.Unmarshal(data, &profile); err != nil {
			return nil, err
		}
		return NewServer(context.WithoutCancel(ctx), profile, queue.FromEnv())
	})
}

type Config = queue.Config

func NewServer(ctx context.Context, profile session.Profile, cfg Config, options ...Option) (*server.Server, error) {
	if err := profile.Validate(); err != nil {
		return nil, err
	}
	region := os.Getenv("REGION")
	if region != "eu" && region != "us" {
		return nil, errors.New("invalid REGION")
	}
	endpoint, zone := os.Getenv("ENGINE_HTTP"), os.Getenv("ENGINE_ZONE")
	s := server.New(ctx)
	var broker ports.Queue
	setup := func(a *runtime) {
		a.hooks = append(a.hooks, func(svc *Service) {
			transport := &EngineCommands{Topic: cfg.Topic(region)}
			svc.Outbound.SubscribeEngineInbox(transport.send)
			svc.OnStart(func(ctx context.Context) (context.Context, error) {
				client, err := placementclient.NewEngine(endpoint, region, &http.Client{Timeout: 5 * time.Second})
				if err != nil {
					return ctx, err
				}
				broker, err = cfg.Open(ctx, "")
				if err != nil {
					return ctx, err
				}
				s.OnClose(broker.Close)
				transport.Publisher, transport.Confirmations = broker, client
				a.workers = append(a.workers, &target{Target: Target{ID: c.EngineID(region + "-1"), Commands: queuedCommands{svc.Messages}, Limit: client.Limit}})
				if zone != "" {
					vm, err := gce.New(ctx, cfg.Project, zone, cfg.Group(region))
					if err != nil {
						return ctx, err
					}
					a.fleet = &fleet{power: vm, endpoint: endpoint}
				}
				return ctx, nil
			})
		})
	}
	lobby, err := newLobby(s.Context, profile, region, profile.Encoding() == "binary" || os.Getenv("MILLSMESS_AUDIO") == "1", 512, nil, append([]Option{setup}, options...)...)
	if err != nil {
		s.Close()
		return nil, err
	}
	s.HTTPRouter = lobby.Service().HTTP
	s.Manage(lobby.Service())
	s.Health(func(ctx context.Context) bool { return broker.Ping(ctx) == nil })
	return s.Ready()
}

type Lobby interface {
	Service() *Service
	http.Handler
	ports.Placement
}

// Option configures one regional Inspector.
type Option func(*runtime)

func WithHooks(register ...RegisterHooks) Option {
	return func(a *runtime) { a.hooks = append(a.hooks, register...) }
}

func (b *placement) Service() *Service { return b.ins }

// NewLobby binds one region to its placement workers.
func NewLobby(ctx context.Context, profile session.Profile, region string, video bool, budget int, workers []Target, options ...Option) (Lobby, error) {
	lobby, err := newLobby(ctx, profile, region, video, budget, workers, options...)
	if err != nil {
		return nil, err
	}
	if err = lobby.Service().Start(); err != nil {
		return nil, err
	}
	return lobby, nil
}

func newLobby(ctx context.Context, profile session.Profile, region string, video bool, budget int, workers []Target, options ...Option) (Lobby, error) {
	a := &runtime{
		profile: profile, region: c.RegionID(region), video: video, budget: budget,
		rooms: map[c.RoomID]*room{}, online: map[c.ConnectionID]*peer{}, byPlayer: map[c.PlayerID][]*peer{},
	}
	for _, option := range options {
		option(a)
	}
	for _, w := range workers {
		a.workers = append(a.workers, &target{Target: w})
	}
	svc, err := NewDefault(ctx, a, a.hooks...)
	if err != nil {
		return nil, err
	}
	a.ins = svc
	lobby := &placement{runtime: a}
	svc.HTTP.Handle("POST /"+region+"/placement", lobby)
	return lobby, nil
}
