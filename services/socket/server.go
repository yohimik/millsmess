package socket

import (
	"context"
	"flag"
	"net/http"
	"net/url"
	"os"
	"path"
	"strings"

	"github.com/yohimik/millsmess/pkg/adapters/dgrrws"
	"github.com/yohimik/millsmess/pkg/adapters/gce"
	placementhttp "github.com/yohimik/millsmess/pkg/adapters/placement"
	"github.com/yohimik/millsmess/pkg/ports"
	"github.com/yohimik/millsmess/pkg/regions"
	"github.com/yohimik/millsmess/pkg/server"
)

type Config struct {
	Hooks []RegisterHooks
	// OnConnect runs after PlayerConnected has been sent to this socket.
	OnConnect                                         func(*Service, *Socket)
	Directory, AllowedOrigin, InspectorAudience       string
	Region, InspectorURL, EngineURL, WSDriver, WSPath string
}

func FromEnv() Config {
	return Config{
		InspectorAudience: os.Getenv("INSPECTOR_AUDIENCE"), Directory: os.Getenv("REGION_DIRECTORY"), AllowedOrigin: os.Getenv("GAME_ORIGIN"),
		Region: os.Getenv("REGION"), InspectorURL: os.Getenv("INSPECTOR_URL"), EngineURL: os.Getenv("ENGINE_URL"),
		WSDriver: os.Getenv("WS_DRIVER"), WSPath: os.Getenv("WS_PATH"),
	}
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
	var directory regions.Directory
	if cfg.Directory != "" {
		var err error
		directory, ins, err = regions.ParseDirectory(cfg.Directory, region)
		if err != nil {
			return nil, err
		}
	}
	base, err := url.Parse(ins)
	if err != nil || base.Host == "" || eng == "" || (region != "us" && region != "eu") {
		return nil, invalid
	}
	ws, err := dgrrws.New(cfg.WSDriver, true)
	if err != nil {
		return nil, err
	}
	central := ins
	for _, entry := range directory.Regions {
		if entry.ID == directory.Default {
			central = entry.Inspector
		}
	}
	admissionClient, regionalClient := http.DefaultClient, http.DefaultClient
	if cfg.InspectorAudience != "" {
		if central != cfg.InspectorAudience || !strings.HasPrefix(central, "https://") {
			return nil, invalid
		}
		admissionClient, err = gce.ServiceClient(ctx, central)
		if err != nil {
			return nil, err
		}
		if ins == central {
			regionalClient = admissionClient
		}
	}
	p := &proxy{
		inspector: placementhttp.HTTP{Endpoint: ins + "/" + region + "/placement", Client: regionalClient},
		admission: placementhttp.HTTP{Endpoint: central + "/connections", Client: admissionClient},
		dialer:    ws, engine: eng,
	}
	return start(ctx, cfg, ws, p, nil)
}

type LocalInspector interface {
	ports.Placement
	ports.Admission
}

func Local(ctx context.Context, cfg Config, placement LocalInspector, session LocalSession) (*server.Server, error) {
	ws, err := dgrrws.New(cfg.WSDriver, true)
	if err != nil {
		return nil, err
	}
	cfg.Region = "local"
	return start(ctx, cfg, ws, &proxy{inspector: placement, admission: placement}, session)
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
	svc, err := New(s.Context, p, append([]RegisterHooks{p.register}, cfg.Hooks...)...)
	if err != nil {
		s.Close()
		return nil, err
	}
	s.Manage(svc)
	g := gateway{service: svc, region: cfg.Region, local: session, onConnect: cfg.OnConnect}
	upgrade := svc.Gateway(ws, func(ctx context.Context, conn Stream) { g.play(ctx, publicStream{conn}) })
	// A bare "/" pattern is a subtree in net/http. Match only the configured path.
	pattern := route
	if route == "/" {
		pattern = "/{$}"
	}
	s.HandleFunc("GET "+pattern, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.EscapedPath() != route {
			http.NotFound(w, r)
			return
		}
		if cfg.AllowedOrigin != "" && len(r.Header.Values("Origin")) == 1 && r.Header.Get("Origin") == cfg.AllowedOrigin {
			r = r.Clone(r.Context())
			r.Header.Del("Origin")
		}
		upgrade(w, r)
	})
	return s, nil
}
