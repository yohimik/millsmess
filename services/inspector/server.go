package inspector

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"time"

	"github.com/yohimik/millsmess/pkg/adapters/gce"
	"github.com/yohimik/millsmess/pkg/adapters/guestapi"
	placementclient "github.com/yohimik/millsmess/pkg/adapters/placement"
	c "github.com/yohimik/millsmess/pkg/contracts"
	"github.com/yohimik/millsmess/pkg/ports"
	"github.com/yohimik/millsmess/pkg/queue"
	"github.com/yohimik/millsmess/pkg/regions"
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
	directory, local, err := regions.ParseDirectory(os.Getenv("REGION_DIRECTORY"), region)
	if err != nil {
		s.Close()
		return nil, err
	}
	key, err := hex.DecodeString(os.Getenv("AUTH_SIGNING_KEY"))
	if err != nil || len(key) != 32 || [32]byte(key) == [32]byte{} {
		s.Close()
		return nil, errors.New("AUTH_SIGNING_KEY must be 32 nonzero random bytes in hex")
	}
	guests := NewGuests([32]byte(key))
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
	lobby, api, _, err := NewLobby(s.Context, guests, profile, region, profile.Encoding() == "binary", 512, []Target{worker}, options...)
	if err != nil {
		s.Close()
		return nil, err
	}
	s.Manage(lobby.Service())
	private := func(h http.Handler) http.Handler { return h }
	bucket, caller, audience := os.Getenv("SITE_BUCKET"), os.Getenv("SOCKET_SERVICE_ACCOUNT"), os.Getenv("INSPECTOR_AUDIENCE")
	if bucket != "" || caller != "" || audience != "" {
		if caller == "" || audience != local || directory.Default != region {
			s.Close()
			return nil, errors.New("public Inspector requires the default region, its own audience and a Socket service account")
		}
		private = gce.RequireServiceAccount(audience, caller)
		if bucket != "" {
			s.Handle("GET /", site(&url.URL{Scheme: "https", Host: "storage.googleapis.com", Path: "/" + bucket}))
		}
	}
	if directory.Default == region {
		s.Handle("GET /regions", directory.Public())
		s.Handle("POST /connections", private(http.HandlerFunc(lobby.(*placement).watch)))
	}
	s.Handle("POST /graphql", api)
	s.Handle("POST /"+region+"/placement", private(lobby))
	s.Health(func(ctx context.Context) bool { return broker.Ping(ctx) == nil })
	return s, nil
}

type Lobby interface {
	Service() *Service
	http.Handler
	ports.Placement
	ports.Admission
}

// Option configures one regional Inspector.
type Option func(*runtime)

func WithHooks(register ...RegisterHooks) Option {
	return func(a *runtime) { a.hooks = append(a.hooks, register...) }
}

func (b *placement) Service() *Service { return b.ins }

// WithConnectionsPerPrincipal sets the installation-wide connection limit.
func WithConnectionsPerPrincipal(limit int) Option {
	return func(a *runtime) { a.maxConnections = limit }
}

// NewLobby binds one region to a common Inspector identity authority.
func NewLobby(ctx context.Context, guests *Guests, profile session.Profile, region string, video bool, budget int, workers []Target, options ...Option) (Lobby, http.HandlerFunc, func(), error) {
	a := &runtime{
		Guests: guests, profile: profile, region: region, video: video, budget: budget,
		rooms: map[string]*room{}, online: map[c.ID]*peer{}, byPlayer: map[c.ID][]*peer{},
		maxConnections: 2,
	}
	if raw, set := os.LookupEnv("MILLSMESS_INSPECTOR_CONNECTIONS_PER_PRINCIPAL"); set {
		a.maxConnections, _ = strconv.Atoi(raw)
	}
	for _, option := range options {
		option(a)
	}
	if a.maxConnections < 1 || a.maxConnections > 16 {
		return nil, nil, nil, errors.New("inspector.connectionsPerPrincipal must be an integer from 1 to 16")
	}
	a.connections = &connectionLimit{max: a.maxConnections, users: make(map[c.ID][]*connection)}
	for _, w := range workers {
		a.workers = append(a.workers, &target{Target: w})
	}
	svc, err := New(ctx, a, a.hooks...)
	if err != nil {
		return nil, nil, nil, err
	}
	a.ins = svc
	return &placement{runtime: a}, guests.PublicAPI(guestapi.GraphQL{}, svc), svc.Stop, nil
}
