package inspector

import (
	"context"
	"encoding/json"
	"flag"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/yohimik/millsmess/internal/backends"
	"github.com/yohimik/millsmess/internal/server"
	"github.com/yohimik/millsmess/pkg/adapters/gce"
	"github.com/yohimik/millsmess/pkg/adapters/guestapi"
	placementclient "github.com/yohimik/millsmess/pkg/adapters/placement"
	"github.com/yohimik/millsmess/pkg/ports"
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
		return NewServer(ctx, profile, backends.FromEnv())
	})
}

type Config = backends.Config

func NewServer(ctx context.Context, profile session.Profile, cfg Config) (*server.Server, error) {
	if err := profile.Validate(); err != nil {
		return nil, err
	}
	s := server.New(ctx)
	queue, err := cfg.OpenQueue(s, "")
	if err != nil {
		s.Close()
		return nil, err
	}
	guests := NewGuests([32]byte{})
	for _, region := range []string{"us", "eu"} {
		id := region + "-1"
		endpoint := os.Getenv("ENGINE_HTTP_" + strings.ToUpper(region))
		client, err := placementclient.NewEngine(endpoint, region, &http.Client{Timeout: 5 * time.Second})
		if err != nil {
			s.Close()
			return nil, err
		}
		worker := Target{ID: id, Commands: EngineCommands{Topic: backends.Topic(region), Publisher: queue, Confirmations: client}, Limit: client.Limit}
		lobby, api, stop, err := NewLobby(s.Context, guests, profile, region, profile.RTCInput, 512, []Target{worker})
		if err != nil {
			s.Close()
			return nil, err
		}
		s.OnClose(stop)
		if zone := os.Getenv("ENGINE_ZONE_" + strings.ToUpper(region)); zone != "" {
			vm, err := gce.New(s.Context, cfg.Project, zone, "stare-"+region)
			if err != nil {
				s.Close()
				return nil, err
			}
			rt := lobby.(*placement).runtime
			rt.warming = true
			go rt.manage(s.Context, &fleet{power: vm, endpoint: endpoint})
		}
		if region == "us" {
			s.Handle("POST /graphql", api)
		}
		s.Handle("POST /"+region+"/placement", lobby)
	}
	s.Health(func(ctx context.Context) bool { return queue.Ping(ctx) == nil })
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
