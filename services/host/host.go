// Package host runs the stock services or a registered native game.
package host

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	browser "github.com/staringfun/millsmess/clients/typescript"
	"github.com/staringfun/millsmess/engine/wasm"
	"github.com/staringfun/millsmess/pkg/adapters/dgrrws"
	"github.com/staringfun/millsmess/pkg/adapters/guestapi"
	"github.com/staringfun/millsmess/pkg/adapters/pion"
	"github.com/staringfun/millsmess/pkg/adapters/ws"
	"github.com/staringfun/millsmess/pkg/ports"
	"github.com/staringfun/millsmess/services/engine"
	"github.com/staringfun/millsmess/services/inspector"
	"github.com/staringfun/millsmess/services/socket"
)

func Main(module engine.Module) {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:], module); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context, args []string, module engine.Module) error {
	flags := flag.NewFlagSet("mme", flag.ContinueOnError)
	role := flags.String("role", "local", "local, socket, inspector or engine")
	check := flags.Bool("healthcheck", false, "check server readiness")
	addr := flags.String("listen", "127.0.0.1:8080", "HTTP address")
	nodes := flags.Int("engines", 2, "independent in-process Engine workers")
	video := flags.Bool("video", false, "allow optional WebRTC video chat")
	profileFile := flags.String("profile", "profile.json", "Inspector game profile")
	export := flags.String("export-profile", "", "write the registered game profile and exit")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *check {
		return healthcheck(*addr)
	}
	profile := module.Describe()
	if *export != "" {
		if err := profile.Validate(); err != nil {
			return err
		}
		data, _ := json.MarshalIndent(profile, "", "  ")
		return os.WriteFile(*export, append(data, '\n'), 0644)
	}
	if *role == "inspector" {
		data, err := os.ReadFile(*profileFile)
		if err != nil {
			return err
		}
		if err = json.Unmarshal(data, &profile); err != nil {
			return err
		}
		if err = profile.Validate(); err != nil {
			return err
		}
	}
	log.Printf("MME %s http://%s", *role, *addr)
	if *role != "local" {
		cfg := environment(*role)
		cfg.module, cfg.profile = module, profile
		handler, stop, err := cluster(ctx, cfg)
		if err != nil {
			return err
		}
		defer stop()
		return listen(ctx, *addr, handler)
	}
	return serve(ctx, *addr, *nodes, *video, module)
}

func serve(ctx context.Context, addr string, n int, video bool, module engine.Module) error {
	app, err := local(ctx, n, video, module)
	if err != nil {
		return err
	}
	defer app.close()
	return listen(ctx, addr, app.handler())
}
func listen(ctx context.Context, addr string, handler http.Handler) error {
	server := &http.Server{Addr: addr, Handler: handler, ReadHeaderTimeout: 5 * time.Second}
	done := context.AfterFunc(ctx, func() { server.Close() })
	defer done()
	err := server.ListenAndServe()
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

type webSocket interface {
	ports.Acceptor
	ports.Dialer
}

func webSocketTransport() (webSocket, error) {
	switch os.Getenv("WS_DRIVER") {
	case "", "coder":
		return ws.Transport{}, nil
	case "dgrr":
		return dgrrws.Transport{}, nil
	default:
		return nil, errors.New("WS_DRIVER must be coder or dgrr")
	}
}

func local(ctx context.Context, n int, video bool, module engine.Module) (*runtime, error) {
	if err := module.Describe().Validate(); err != nil {
		return nil, err
	}
	if n < 1 || n > 64 {
		return nil, fmt.Errorf("engines must be between 1 and 64")
	}
	transport, err := webSocketTransport()
	if err != nil {
		return nil, err
	}
	a := &runtime{module: module, profile: module.Describe(), region: "local", listener: transport, api: guestapi.GraphQL{}, media: pion.Relay{}, rooms: map[string]*room{}, online: map[string]*peer{}, video: video}
	a.Guests = inspector.NewGuests([32]byte{})
	if a.ins, err = inspector.New(ctx, a); err != nil {
		return nil, err
	}
	if a.sock, err = socket.New(ctx, &gateway{runtime: a}); err != nil {
		a.close()
		return nil, err
	}
	for i := range n {
		w := &worker{id: fmt.Sprintf("node-%d", i+1), runtime: a}
		if w.service, err = engine.New(ctx, w); err != nil {
			a.close()
			return nil, err
		}
		a.workers = append(a.workers, w)
		go w.run()
	}
	return a, nil
}
func (a *runtime) close() {
	for _, w := range a.workers {
		w.service.Stop()
	}
	if a.sock != nil {
		a.sock.Stop()
	}
	a.ins.Stop()
}
func (a *runtime) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /graphql", a.PublicAPI(a.api, a.ins))
	mux.HandleFunc("GET /ws", a.sock.Gateway(a.listener, a.play))
	mountWeb(mux, a.region)
	return mux
}
func mountWeb(mux *http.ServeMux, region string) {
	mux.HandleFunc("GET /region", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(region)) })
	mux.HandleFunc("GET /session.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/javascript")
		w.Write(wasm.Module)
	})
	mux.HandleFunc("GET /client.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/javascript")
		w.Write(browser.Module)
	})
	dir := os.Getenv("WEB_DIR")
	if dir == "" {
		dir = "web"
	}
	demo := os.Getenv("DEMO_PAGE")
	if demo == "" {
		demo = filepath.Join("..", "web", "index.html")
	}
	mux.HandleFunc("GET /demo", func(w http.ResponseWriter, r *http.Request) { http.ServeFile(w, r, demo) })
	mux.Handle("/", http.FileServer(http.Dir(dir)))
}
