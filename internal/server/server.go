package server

import (
	"context"
	"errors"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

type Server struct {
	*http.ServeMux
	Context context.Context
	cancel  context.CancelFunc
	closers []func()
}

func New(parent context.Context) *Server {
	ctx, cancel := context.WithCancel(parent)
	return &Server{ServeMux: http.NewServeMux(), Context: ctx, cancel: cancel}
}

func (s *Server) OnClose(f func()) { s.closers = append(s.closers, f) }

func (s *Server) Close() {
	s.cancel()
	for i := len(s.closers) - 1; i >= 0; i-- {
		s.closers[i]()
	}
}

func (s *Server) Health(ready func(context.Context) bool) {
	s.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if ready != nil && !ready(ctx) {
			http.Error(w, "unavailable", 503)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
}

func Main(run func(context.Context, []string) error) {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:]); err != nil {
		log.Fatal(err)
	}
}

func Run(ctx context.Context, args []string, flags *flag.FlagSet, start func() (*Server, error)) error {
	check := flags.Bool("healthcheck", false, "check server readiness")
	addr := flags.String("listen", "127.0.0.1:8080", "HTTP address")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *check {
		return healthcheck(*addr)
	}
	s, err := start()
	if err != nil || s == nil {
		return err
	}
	defer s.Close()
	log.Printf("MME %s http://%s", flags.Name(), *addr)
	return listen(ctx, *addr, s)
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

func healthcheck(addr string) error {
	resp, err := (&http.Client{Timeout: 2 * time.Second}).Get("http://" + addr + "/healthz")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return errors.New("server unavailable")
	}
	return nil
}
