package inspector

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/yohimik/kit/pkg/config"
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
		var inline string
		server.MustBindEnv(config.Fields{"millsmess_profile": config.String(&inline)})
		data := []byte(inline)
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
	var region, endpoint, zone, audio string
	server.MustBindEnv(config.Fields{
		"region":          config.String(&region),
		"engine_http":     config.String(&endpoint),
		"engine_zone":     config.String(&zone),
		"millsmess_audio": config.String(&audio),
	})
	if region != "eu" && region != "us" {
		return nil, errors.New("invalid REGION")
	}
	s := server.New(ctx)
	var brokers []ports.Queue
	endpoints := strings.Split(endpoint, ",")
	setup := func(a *runtime) {
		a.hooks = append(a.hooks, func(svc *Service) {
			svc.Outbound.SubscribeEngineInbox(sendToNode)
			svc.OnStart(func(ctx context.Context) (context.Context, error) {
				for i, addr := range endpoints {
					client, err := placementclient.NewEngine(addr, region, &http.Client{Timeout: 5 * time.Second})
					if err != nil {
						return ctx, err
					}
					node := cfg
					node.Node = i + 1
					broker, err := node.Open(ctx, "")
					if err != nil {
						return ctx, err
					}
					brokers = append(brokers, broker)
					s.OnClose(broker.Close)
					transport := &EngineCommands{Topic: node.Topic(region), Publisher: broker, Confirmations: client}
					id := c.EngineID(region + "-" + strconv.Itoa(i+1))
					a.workers = append(a.workers, &target{Target: Target{ID: id, Commands: queuedCommands{svc.Messages, transport}, Limit: client.Limit, Capacity: client.Capacity}})
				}
				a.reserve = len(endpoints) > 1
				if zone != "" {
					vm, err := gce.New(ctx, cfg.Project, zone, cfg.Group(region))
					if err != nil {
						return ctx, err
					}
					a.fleet = &fleet{power: vm, endpoint: endpoints[0]}
				}
				return ctx, nil
			})
		})
	}
	lobby, err := newLobby(s.Context, profile, region, profile.Encoding() == "binary" || audio == "1", 512, nil, append([]Option{setup}, options...)...)
	if err != nil {
		s.Close()
		return nil, err
	}
	s.HTTPRouter = lobby.Service().HTTP
	s.Manage(lobby.Service())
	s.Health(func(ctx context.Context) bool {
		for _, b := range brokers {
			if b.Ping(ctx) != nil {
				return false
			}
		}
		return true
	})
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
