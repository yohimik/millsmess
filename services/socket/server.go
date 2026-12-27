package socket

import (
	"context"
	"flag"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	browser "github.com/yohimik/millsmess/clients/typescript"
	"github.com/yohimik/millsmess/engine/wasm"
	"github.com/yohimik/millsmess/internal/regions"
	"github.com/yohimik/millsmess/internal/server"
	"github.com/yohimik/millsmess/internal/transport"
	placementhttp "github.com/yohimik/millsmess/pkg/adapters/placement"
	"github.com/yohimik/millsmess/pkg/ports"
)

type Config struct {
	Hooks []RegisterHooks
	// OnConnect runs after both local subscriptions are ready, before the next read.
	OnConnect                                                   func(*Service, *Socket)
	Directory, AllowedOrigin, SiteBucket                        string
	directory                                                   regions.Directory
	Region, InspectorURL, EngineURL, WSDriver, WebDir, DemoPage string
}

func FromEnv() Config {
	return Config{Directory: os.Getenv("REGION_DIRECTORY"), AllowedOrigin: os.Getenv("GAME_ORIGIN"), SiteBucket: os.Getenv("SITE_BUCKET"), Region: os.Getenv("REGION"), InspectorURL: os.Getenv("INSPECTOR_URL"), EngineURL: os.Getenv("ENGINE_URL"), WSDriver: os.Getenv("WS_DRIVER"), WebDir: os.Getenv("WEB_DIR"), DemoPage: os.Getenv("DEMO_PAGE")}
}

func Main() { server.Main(run) }

func run(ctx context.Context, args []string) error {
	return server.Run(ctx, args, flag.NewFlagSet("socket", flag.ContinueOnError), func() (*server.Server, error) { return NewServer(context.WithoutCancel(ctx), FromEnv()) })
}

func NewServer(ctx context.Context, cfg Config) (*server.Server, error) {
	region, ins, eng := cfg.Region, cfg.InspectorURL, cfg.EngineURL
	if cfg.Directory != "" {
		var err error
		cfg.directory, ins, err = regions.Parse(cfg.Directory, region)
		if err != nil {
			return nil, err
		}
	}
	base, err := url.Parse(ins)
	if err != nil || base.Host == "" || eng == "" || (region != "us" && region != "eu") {
		return nil, invalid
	}
	ws, err := transport.WebSocket(cfg.WSDriver, true)
	if err != nil {
		return nil, err
	}
	central := ins
	for _, entry := range cfg.directory.Regions {
		if entry.ID == cfg.directory.Default {
			central = entry.Inspector
		}
	}
	p := &proxy{
		inspector: placementhttp.HTTP{Endpoint: ins + "/" + region + "/placement", Client: http.DefaultClient},
		admission: placementhttp.HTTP{Endpoint: central + "/connections", Client: http.DefaultClient},
		dialer:    ws, engine: eng,
	}
	api := &httputil.ReverseProxy{Rewrite: func(r *httputil.ProxyRequest) {
		r.SetURL(base)
	}}
	return start(ctx, cfg, ws, p, api, nil)
}

type LocalInspector interface {
	ports.Placement
	ports.Admission
}

func Local(ctx context.Context, cfg Config, placement LocalInspector, api http.Handler, session LocalSession) (*server.Server, error) {
	ws, err := transport.WebSocket(cfg.WSDriver, true)
	if err != nil {
		return nil, err
	}
	cfg.Region = "local"
	return start(ctx, cfg, ws, &proxy{inspector: placement, admission: placement}, api, session)
}

func start(ctx context.Context, cfg Config, ws ports.Acceptor, p *proxy, api http.Handler, session LocalSession) (*server.Server, error) {
	s := server.New(ctx)
	svc, err := New(s.Context, p, append([]RegisterHooks{p.register}, cfg.Hooks...)...)
	if err != nil {
		s.Close()
		return nil, err
	}
	s.Manage(svc)
	g := gateway{service: svc, local: session, onConnect: cfg.OnConnect}
	gatewayHandler := svc.Gateway(ws, func(ctx context.Context, conn Stream) { g.play(ctx, publicStream{conn}) })
	s.HandleFunc("GET /ws", func(w http.ResponseWriter, r *http.Request) {
		if cfg.AllowedOrigin != "" && len(r.Header.Values("Origin")) == 1 && r.Header.Get("Origin") == cfg.AllowedOrigin {
			// The game and this regional Socket have different public hostnames.
			r = r.Clone(r.Context())
			r.Header.Del("Origin")
		}
		gatewayHandler(w, r)
	})
	if cfg.Directory != "" {
		s.Handle("GET /regions", cfg.directory.Public())
	}
	s.Handle("POST /graphql", api)
	mountWeb(s.ServeMux, cfg)
	s.Health(nil)
	return s, nil
}

func mountWeb(mux *http.ServeMux, cfg Config) {
	region := cfg.Region
	mux.HandleFunc("GET /region", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(region)) })
	mux.HandleFunc("GET /session.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/javascript")
		w.Write(wasm.Module)
	})
	mux.HandleFunc("GET /client.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/javascript")
		w.Write(browser.Module)
	})
	if cfg.SiteBucket != "" {
		mux.Handle("GET /", site(&url.URL{Scheme: "https", Host: "storage.googleapis.com", Path: "/" + cfg.SiteBucket}))
		return
	}
	dir := cfg.WebDir
	if dir == "" {
		dir = "web"
	}
	demo := cfg.DemoPage
	if demo == "" {
		demo = filepath.Join(dir, "demo.html")
	}
	mux.HandleFunc("GET /demo", func(w http.ResponseWriter, r *http.Request) { http.ServeFile(w, r, demo) })
	mux.Handle("/", http.FileServer(http.Dir(dir)))
}

// Serve only anonymous object requests. Room links boot the same game page.
func site(bucket *url.URL) http.Handler {
	return &httputil.ReverseProxy{Rewrite: func(p *httputil.ProxyRequest) {
		r := p.Out
		r.Header = make(http.Header)
		r.URL.RawQuery = ""
		if r.URL.Path == "/" || strings.HasPrefix(r.URL.Path, "/us-") || strings.HasPrefix(r.URL.Path, "/eu-") {
			r.URL.Path = "/index.html"
			r.URL.RawPath = ""
		}
		p.SetURL(bucket)
	}}
}
