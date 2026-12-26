package socket

import (
	"context"
	"flag"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"

	browser "github.com/yohimik/millsmess/clients/typescript"
	"github.com/yohimik/millsmess/engine/wasm"
	"github.com/yohimik/millsmess/internal/server"
	"github.com/yohimik/millsmess/internal/transport"
	placementhttp "github.com/yohimik/millsmess/pkg/adapters/placement"
	"github.com/yohimik/millsmess/pkg/ports"
)

type Config struct {
	Region, InspectorURL, EngineURL, WSDriver, WebDir, DemoPage string
}

func FromEnv() Config {
	return Config{Region: os.Getenv("REGION"), InspectorURL: os.Getenv("INSPECTOR_URL"), EngineURL: os.Getenv("ENGINE_URL"), WSDriver: os.Getenv("WS_DRIVER"), WebDir: os.Getenv("WEB_DIR"), DemoPage: os.Getenv("DEMO_PAGE")}
}

func Main() { server.Main(run) }

func run(ctx context.Context, args []string) error {
	return server.Run(ctx, args, flag.NewFlagSet("socket", flag.ContinueOnError), func() (*server.Server, error) { return NewServer(ctx, FromEnv()) })
}

func NewServer(ctx context.Context, cfg Config) (*server.Server, error) {
	region, ins, eng := cfg.Region, cfg.InspectorURL, cfg.EngineURL
	base, err := url.Parse(ins)
	if err != nil || base.Host == "" || eng == "" || (region != "us" && region != "eu") {
		return nil, invalid
	}
	ws, err := transport.WebSocket(cfg.WSDriver)
	if err != nil {
		return nil, err
	}
	p := &proxy{inspector: placementhttp.HTTP{Endpoint: ins + "/" + region + "/placement", Client: http.DefaultClient}, dialer: ws, engine: eng}
	api := &httputil.ReverseProxy{Rewrite: func(r *httputil.ProxyRequest) {
		r.SetURL(base)
	}}
	return start(ctx, cfg, ws, p, api, nil)
}

func Local(ctx context.Context, cfg Config, placement ports.Placement, api http.Handler, session LocalSession) (*server.Server, error) {
	ws, err := transport.WebSocket(cfg.WSDriver)
	if err != nil {
		return nil, err
	}
	cfg.Region = "local"
	return start(ctx, cfg, ws, &proxy{inspector: placement}, api, session)
}

func start(ctx context.Context, cfg Config, ws ports.Acceptor, p *proxy, api http.Handler, session LocalSession) (*server.Server, error) {
	s := server.New(ctx)
	svc, err := New(s.Context, p)
	if err != nil {
		s.Close()
		return nil, err
	}
	s.OnClose(svc.Stop)
	g := gateway{service: svc, local: session}
	s.HandleFunc("GET /ws", svc.Gateway(ws, g.play))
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
