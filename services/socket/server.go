package socket

import (
	"context"
	"flag"
	"net/http"
	"net/url"
	"path"
	"strings"

	"github.com/yohimik/kit/pkg/config"
	"github.com/yohimik/millsmess/pkg/adapters/dgrrws"
	"github.com/yohimik/millsmess/pkg/adapters/gce"
	placementhttp "github.com/yohimik/millsmess/pkg/adapters/placement"
	"github.com/yohimik/millsmess/pkg/ports"
	"github.com/yohimik/millsmess/pkg/server"
)

type Config struct {
	Hooks []RegisterHooks
	// OnConnect runs after PlayerConnected has been sent to this socket.
	OnConnect                                         func(*Service, *Socket)
	NotaryURL, NotaryAudience, AllowedOrigin          string
	InspectorAudience                                 string
	Region, InspectorURL, EngineURL, WSDriver, WSPath string
}

func FromEnv() Config {
	var cfg Config
	server.MustBindEnv(config.Fields{
		"notary_url":         config.String(&cfg.NotaryURL),
		"notary_audience":    config.String(&cfg.NotaryAudience),
		"inspector_audience": config.String(&cfg.InspectorAudience),
		"game_origin":        config.String(&cfg.AllowedOrigin),
		"region":             config.String(&cfg.Region),
		"inspector_url":      config.String(&cfg.InspectorURL),
		"engine_url":         config.String(&cfg.EngineURL),
		"ws_driver":          config.String(&cfg.WSDriver),
		"ws_path":            config.String(&cfg.WSPath),
	})
	return cfg
}

func Main() { server.Main(run) }

func run(ctx context.Context, args []string) error {
	cfg := FromEnv()
	return server.Run(ctx, args, flag.NewFlagSet("socket", flag.ContinueOnError), func() (*server.Server, error) {
		return NewServer(context.WithoutCancel(ctx), cfg)
	}, socketProbe(cfg.WSPath))
}

func NewServer(ctx context.Context, cfg Config) (*server.Server, error) {
	region, ins, eng := cfg.Region, cfg.InspectorURL, cfg.EngineURL
	base, err := url.Parse(ins)
	if err != nil || base.Host == "" || eng == "" || (region != "us" && region != "eu") {
		return nil, invalid
	}
	ws, err := dgrrws.New(cfg.WSDriver, true)
	if err != nil {
		return nil, err
	}
	notary, err := url.Parse(cfg.NotaryURL)
	if err != nil || notary.Host == "" || notary.User != nil || notary.RawQuery != "" || notary.Fragment != "" || notary.Path != "" || (notary.Scheme != "http" && notary.Scheme != "https") {
		return nil, invalid
	}
	client := func(ctx context.Context, endpoint, audience string) (*http.Client, error) {
		if audience == "" {
			return http.DefaultClient, nil
		}
		if endpoint != audience || !strings.HasPrefix(endpoint, "https://") {
			return nil, invalid
		}
		return gce.ServiceClient(ctx, audience)
	}
	p := &proxy{region: region, dialer: dgrrws.Transport{}, engine: eng}
	setup := func(svc *Service) {
		svc.OnStart(func(ctx context.Context) (context.Context, error) {
			admission, err := client(ctx, cfg.NotaryURL, cfg.NotaryAudience)
			if err != nil {
				return ctx, err
			}
			regional, err := client(ctx, ins, cfg.InspectorAudience)
			if err != nil {
				return ctx, err
			}
			p.inspector = placementhttp.HTTP{Endpoint: ins + "/" + region + "/placement", Client: regional}
			p.notary = placementhttp.Notary{Base: cfg.NotaryURL, Client: admission}
			return ctx, nil
		})
	}
	cfg.Hooks = append([]RegisterHooks{setup}, cfg.Hooks...)
	return start(ctx, cfg, ws, p, nil)
}

func Local(ctx context.Context, cfg Config, placement ports.Placement, authority ports.Notary, session LocalSession) (*server.Server, error) {
	ws, err := dgrrws.New(cfg.WSDriver, true)
	if err != nil {
		return nil, err
	}
	if cfg.Region == "" {
		cfg.Region = "local"
	}
	return start(ctx, cfg, ws, &proxy{inspector: placement, notary: authority}, session)
}

func start(ctx context.Context, cfg Config, ws ports.Acceptor, p *proxy, session LocalSession) (*server.Server, error) {
	route := cfg.WSPath
	if route == "" {
		route = "/"
	}
	if !strings.HasPrefix(route, "/") || path.Clean(route) != route || (&url.URL{Path: route}).EscapedPath() != route {
		return nil, invalid
	}
	s := server.New(ctx)
	svc, err := NewDefault(s.Context, p, cfg.Hooks...)
	if err != nil {
		s.Close()
		return nil, err
	}
	s.HTTPRouter = svc.HTTP
	s.Manage(svc)
	g := gateway{service: svc, region: cfg.Region, local: session, onConnect: cfg.OnConnect}
	upgrade := svc.Gateway(ws, func(ctx context.Context, conn Stream) { g.play(ctx, publicStream{conn}) })
	// A bare "/" pattern is a subtree in net/http. Match only the configured path.
	pattern := route
	if route == "/" {
		pattern = "/{$}"
	}
	s.HandleFunc("GET "+pattern, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.EscapedPath() != route {
			http.NotFound(w, r)
			return
		}
		allowed := cfg.AllowedOrigin != "" && len(r.Header.Values("Origin")) == 1 && r.Header.Get("Origin") == cfg.AllowedOrigin
		// ServeMux also dispatches HEAD to GET. Browsers cannot issue WS
		// control pings. A bodyless probe never starts a player connection.
		if r.Method == http.MethodHead {
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Vary", "Origin")
			if allowed {
				w.Header().Set("Access-Control-Allow-Origin", cfg.AllowedOrigin)
				w.Header().Set("Timing-Allow-Origin", cfg.AllowedOrigin)
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if allowed {
			r = r.Clone(r.Context())
			r.Header.Del("Origin")
		}
		upgrade(w, r)
	})
	return s.Ready()
}
