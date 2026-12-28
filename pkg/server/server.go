package server

import (
	"context"
	"errors"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"
)

type Server struct {
	*http.ServeMux
	Context  context.Context
	cancel   context.CancelFunc
	closers  []func()
	services []Lifecycle
	mu       sync.Mutex
	active   int
	draining bool
	drained  chan struct{}
	finish   sync.Once
	err      error
}

type Lifecycle interface {
	SoftShutdown() error
	HardShutdown() error
	Stop()
}

func New(parent context.Context) *Server {
	ctx, cancel := context.WithCancel(parent)
	return &Server{ServeMux: http.NewServeMux(), Context: ctx, cancel: cancel, drained: make(chan struct{})}
}

func (s *Server) OnClose(f func())         { s.closers = append(s.closers, f) }
func (s *Server) Manage(service Lifecycle) { s.services = append(s.services, service) }

// Count upgraded WebSockets too. net/http no longer tracks hijacked connections.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	if s.draining || s.Context.Err() != nil {
		s.mu.Unlock()
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	s.active++
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.active--
		if s.draining && s.active == 0 {
			close(s.drained)
		}
		s.mu.Unlock()
	}()
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	stop := context.AfterFunc(s.Context, cancel)
	defer stop()
	s.ServeMux.ServeHTTP(w, r.WithContext(ctx))
}

func (s *Server) drain() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.draining && s.active == 0 {
		close(s.drained)
	}
	s.draining = true
}

// SoftShutdown withdraws readiness before invoking the service hooks.
func (s *Server) SoftShutdown() error {
	s.drain()
	for _, svc := range s.services {
		if err := svc.SoftShutdown(); err != nil {
			return err
		}
	}
	return nil
}

// Shutdown also bounds a soft hook that is waiting on the service context.
func (s *Server) Shutdown(ctx context.Context) error {
	force := context.AfterFunc(ctx, s.Close)
	defer force()
	if err := s.SoftShutdown(); err != nil {
		s.Close()
		return err
	}
	if ctx.Err() != nil {
		s.Close()
		return errors.Join(ctx.Err(), s.err)
	}
	select {
	case <-s.drained:
		s.cleanup(false)
	case <-s.Context.Done():
		s.Close()
	}
	return errors.Join(ctx.Err(), s.err)
}

func (s *Server) Close()              { s.drain(); s.cleanup(true) }
func (s *Server) HardShutdown() error { s.Close(); return s.err }
func (s *Server) Stop()               { s.drain(); s.cleanup(false) }

func (s *Server) cleanup(force bool) {
	s.finish.Do(func() {
		s.cancel()
		for i := len(s.services) - 1; i >= 0; i-- {
			if force {
				s.err = errors.Join(s.err, s.services[i].HardShutdown())
			} else {
				s.services[i].Stop()
			}
		}
		for i := len(s.closers) - 1; i >= 0; i-- {
			s.closers[i]()
		}
	})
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

func Run(ctx context.Context, args []string, flags *flag.FlagSet, start func() (*Server, error), probe ...func(string) error) error {
	check := flags.Bool("healthcheck", false, "check server readiness")
	addr := flags.String("listen", "127.0.0.1:8080", "HTTP address")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *check {
		if len(probe) > 0 {
			return probe[0](*addr)
		}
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

func listen(ctx context.Context, addr string, handler *Server) error {
	server := &http.Server{Addr: addr, Handler: handler, ReadHeaderTimeout: 5 * time.Second}
	done := context.AfterFunc(ctx, func() {
		drain, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := handler.Shutdown(drain); err != nil {
			log.Printf("shutdown: %v", err)
		}
		server.Close()
	})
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
