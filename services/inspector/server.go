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
	s := server.New(ctx)
	broker, err := cfg.Open(s.Context, "")
	if err != nil {
		s.Close()
		return nil, err
	}
	s.OnClose(broker.Close)
	region := os.Getenv("REGION")
	if region != "eu" && region != "us" {
		s.Close()
		return nil, errors.New("invalid REGION")
	}
	id := region + "-1"
	endpoint := os.Getenv("ENGINE_HTTP")
	client, err := placementclient.NewEngine(endpoint, region, &http.Client{Timeout: 5 * time.Second})
	if err != nil {
		s.Close()
		return nil, err
	}
	worker := Target{ID: id, Commands: EngineCommands{Topic: queue.Topic(region), Publisher: broker, Confirmations: client}, Limit: client.Limit}
	if zone := os.Getenv("ENGINE_ZONE"); zone != "" {
		vm, err := gce.New(s.Context, cfg.Project, zone, "stare-"+region)
		if err != nil {
			s.Close()
			return nil, err
		}
		options = append(options, func(a *runtime) { a.fleet = &fleet{power: vm, endpoint: endpoint} })
	}
	lobby, err := NewLobby(s.Context, profile, region, profile.Encoding() == "binary", 512, []Target{worker}, options...)
	if err != nil {
		s.Close()
		return nil, err
	}
	s.Manage(lobby.Service())
	// The deployment restricts ingress to the regional Socket service account.
	s.Handle("POST /"+region+"/placement", lobby)
	s.Health(func(ctx context.Context) bool { return broker.Ping(ctx) == nil })
	return s, nil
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
	a := &runtime{
		profile: profile, region: region, video: video, budget: budget,
		rooms: map[string]*room{}, online: map[c.ID]*peer{}, byPlayer: map[c.ID][]*peer{},
	}
	for _, option := range options {
		option(a)
	}
	for _, w := range workers {
		a.workers = append(a.workers, &target{Target: w})
	}
	svc, err := New(ctx, a, a.hooks...)
	if err != nil {
		return nil, err
	}
	a.ins = svc
	return &placement{runtime: a}, nil
}
