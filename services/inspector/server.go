package inspector

import (
	"context"
	"encoding/json"
	"flag"
	"net/http"
	"os"

	"github.com/staringfun/millsmess/internal/backends"
	"github.com/staringfun/millsmess/internal/server"
	"github.com/staringfun/millsmess/pkg/adapters/guestapi"
	"github.com/staringfun/millsmess/pkg/ports"
	"github.com/staringfun/millsmess/pkg/session"
)

func Main() { server.Main(run) }

func run(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("inspector", flag.ContinueOnError)
	file := flags.String("profile", "profile.json", "game profile")
	return server.Run(ctx, args, flags, func() (*server.Server, error) {
		data, err := os.ReadFile(*file)
		if err != nil {
			return nil, err
		}
		var profile session.Profile
		if err = json.Unmarshal(data, &profile); err != nil {
			return nil, err
		}
		return NewServer(ctx, profile, backends.FromEnv())
	})
}

type Config = backends.Config

func NewServer(ctx context.Context, profile session.Profile, cfg Config) (*server.Server, error) {
	if err := profile.Validate(); err != nil {
		return nil, err
	}
	s := server.New(ctx)
	b, err := cfg.Open(s, "")
	if err != nil {
		s.Close()
		return nil, err
	}
	guests := NewGuests([32]byte{})
	for _, region := range []string{"us", "eu"} {
		id := region + "-1"
		worker := Target{ID: id, Commands: EngineCommands{Topic: backends.Topic(region), Publisher: b.Queue, Confirmations: b.Store},
			Limit: func(ctx context.Context) (int, error) { return b.Store.SessionLimit(ctx, id) }}
		lobby, api, stop, err := NewLobby(s.Context, guests, profile, region, false, 512, []Target{worker})
		if err != nil {
			s.Close()
			return nil, err
		}
		s.OnClose(stop)
		if region == "us" {
			s.Handle("POST /graphql", api)
		}
		s.Handle("POST /"+region+"/placement", lobby)
	}
	s.Health(b.Ready)
	return s, nil
}

type Lobby interface {
	http.Handler
	ports.Placement
}

// NewLobby binds one region to a common Inspector identity authority.
func NewLobby(ctx context.Context, guests *Guests, profile session.Profile, region string, video bool, budget int, workers []Target) (Lobby, http.HandlerFunc, func(), error) {
	a := &runtime{Guests: guests, profile: profile, region: region, video: video, budget: budget, rooms: map[string]*room{}, online: map[string]*peer{}}
	for _, w := range workers {
		a.workers = append(a.workers, &target{Target: w})
	}
	svc, err := New(ctx, a)
	if err != nil {
		return nil, nil, nil, err
	}
	a.ins = svc
	return &placement{runtime: a}, guests.PublicAPI(guestapi.GraphQL{}, svc), svc.Stop, nil
}
