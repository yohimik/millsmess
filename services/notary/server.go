package notary

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/yohimik/kit/pkg/config"
	"github.com/yohimik/millsmess/pkg/adapters/gce"
	"github.com/yohimik/millsmess/pkg/adapters/guestapi"
	c "github.com/yohimik/millsmess/pkg/contracts"
	"github.com/yohimik/millsmess/pkg/regions"
	"github.com/yohimik/millsmess/pkg/server"
)

type fault string

func (f fault) Error() string { return string(f) }

const denied fault = "forbidden"

func newMessageID() c.MessageID { return c.MessageID(rand.Text()) }
func now() c.Timestamp          { return c.Timestamp(time.Now().UTC().Format("2006-01-02T15:04:05.000Z")) }

// Authority is shared by every Socket region in this installation.
type Authority struct {
	*Guests
	repositories
	service        *Service
	maxConnections int
	hooks          []RegisterHooks
}

type Option func(*Authority)

func WithConnectionsPerPrincipal(limit int) Option {
	return func(a *Authority) { a.maxConnections = limit }
}
func WithHooks(register ...RegisterHooks) Option {
	return func(a *Authority) { a.hooks = append(a.hooks, register...) }
}

func NewAuthority(ctx context.Context, key [32]byte, options ...Option) (*Authority, error) {
	a, err := newAuthority(ctx, key, options...)
	if err != nil {
		return nil, err
	}
	if err = a.service.Start(); err != nil {
		return nil, err
	}
	return a, nil
}

func newAuthority(ctx context.Context, key [32]byte, options ...Option) (*Authority, error) {
	a := &Authority{Guests: NewGuests(key), maxConnections: 2}
	server.MustBindEnv(config.Fields{
		"millsmess_notary_connections_per_principal": server.PositiveLimit(&a.maxConnections),
	})
	for _, option := range options {
		option(a)
	}
	if a.maxConnections < 1 || a.maxConnections > 16 {
		return nil, errors.New("notary.connectionsPerPrincipal must be an integer from 1 to 16")
	}
	a.connections = &connectionLimit{max: a.maxConnections, users: make(map[c.PlayerID][]*connection), forgotten: make(map[c.PlayerID]bool)}
	a.access = a.connections
	_, err := NewDefault(ctx, a, a.hooks...)
	if err != nil {
		return nil, err
	}
	return a, nil
}

func (a *Authority) Service() *Service { return a.service }
func (a *Authority) register(svc *Service) {
	a.service = svc
	svc.HTTP.HandleFunc("GET /ping", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusNoContent)
	})
	graph := a.PublicAPI(guestapi.GraphQL{Router: svc.GraphQL, Accounts: a.Guests, Allow: a.allow}, svc)
	svc.HTTP.HandleFunc("POST /graphql", graph)
}
func (a *Authority) GraphQL() http.HandlerFunc { return a.service.HTTP.ServeHTTP }

// LocalDirectory advertises the single shard in an embedded development game.
func (a *Authority) LocalDirectory(socketPath string) http.HandlerFunc {
	return (regions.Directory{Default: "us", Revision: 1, Regions: []regions.Entry{{ID: "us", Sockets: []string{socketPath}}}}).Public()
}

// LocalRegions advertises the two regional gateways of an embedded web game.
func (a *Authority) LocalRegions() http.HandlerFunc {
	return (regions.Directory{Default: "us", Revision: 1, Regions: []regions.Entry{
		{ID: "us", Sockets: []string{"/us/"}},
		{ID: "eu", Sockets: []string{"/eu/"}},
	}}).Public()
}

func (a *Authority) Verify(ctx context.Context, m *c.VerifyToken) (Principal, error) {
	if m == nil || m.Type != c.MessageTypeVerifyToken || m.Version != c.ProtocolVersion {
		return Principal{}, denied
	}
	return a.service.VerifyToken.Call(ctx, m)
}

func (a *Authority) verify(w http.ResponseWriter, r *http.Request) {
	var m c.VerifyToken
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 65536)).Decode(&m) != nil {
		http.Error(w, "invalid request", 400)
		return
	}
	p, err := a.Verify(r.Context(), &m)
	if err != nil {
		http.Error(w, "denied", 403)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(p)
}

func Main() { server.Main(run) }
func run(ctx context.Context, args []string) error {
	return server.Run(ctx, args, flag.NewFlagSet("notary", flag.ContinueOnError), func() (*server.Server, error) { return NewServer(context.WithoutCancel(ctx)) })
}

func NewServer(ctx context.Context, options ...Option) (*server.Server, error) {
	var regionsJSON, signingKey, bucket, caller, audience string
	server.MustBindEnv(config.Fields{
		"region_directory":       config.String(&regionsJSON),
		"auth_signing_key":       config.String(&signingKey),
		"site_bucket":            config.String(&bucket),
		"socket_service_account": config.String(&caller),
		"notary_audience":        config.String(&audience),
	})
	directory, err := regions.ParseDirectory(regionsJSON)
	if err != nil {
		return nil, err
	}
	key, err := hex.DecodeString(signingKey)
	if err != nil || len(key) != 32 || [32]byte(key) == [32]byte{} {
		return nil, errors.New("AUTH_SIGNING_KEY must be 32 nonzero random bytes in hex")
	}
	private := func(h http.Handler) http.Handler { return h }
	if bucket != "" || caller != "" || audience != "" {
		if caller == "" || !strings.HasPrefix(audience, "https://") {
			return nil, errors.New("public Notary requires its own audience and a Socket service account")
		}
		private = gce.RequireServiceAccount(audience, caller)
	}
	s := server.New(ctx)
	a, err := newAuthority(s.Context, [32]byte(key), options...)
	if err != nil {
		s.Close()
		return nil, err
	}
	s.HTTPRouter = a.Service().HTTP
	s.Manage(a.Service())
	s.Handle("GET /regions", directory.Public())
	s.Handle("POST /account", private(http.HandlerFunc(a.account)))
	s.Handle("POST /verify", private(http.HandlerFunc(a.verify)))
	s.HandleStream("POST /connections", private(http.HandlerFunc(a.watch)))
	if bucket != "" {
		s.Handle("GET /", site(&url.URL{Scheme: "https", Host: "storage.googleapis.com", Path: "/" + bucket}))
	}
	s.Health(func(context.Context) bool { return true })
	return s.Ready()
}
