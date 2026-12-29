package server

import (
	"context"
	"errors"
	"flag"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/valyala/fasthttp"
	"github.com/yohimik/kit/pkg/pubsub"
)

type Server struct {
	*HTTPRouter
	Context             context.Context
	cancel              context.CancelFunc
	closeEvents         pubsub.StaticPool
	closeCount          int
	services            []Lifecycle
	mu                  sync.Mutex
	active              int
	draining            bool
	drained             chan struct{}
	start, soft, finish sync.Once
	startErr, softErr   error
	err                 error
}

type Lifecycle interface {
	Start() error
	SoftStop() error
	HardStop() error
}

func New(parent context.Context) *Server {
	ctx, cancel := context.WithCancel(parent)
	return &Server{HTTPRouter: NewHTTPRouter(), Context: ctx, cancel: cancel, drained: make(chan struct{})}
}

// OnClose registers resources acquired during setup or Start. Each resource
// has a separate event so its dependencies can be released in reverse order.
func (s *Server) OnClose(f func()) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if f == nil || s.draining {
		return false
	}
	if !s.closeEvents.Subscribe(s.closeCount, pubsub.HandlerFunc(func(ctx context.Context) (context.Context, error) {
		f()
		return ctx, nil
	})) {
		return false
	}
	s.closeCount++
	return true
}
func (s *Server) Manage(service Lifecycle) { s.services = append(s.services, service) }

// Start initializes managed services before the server can advertise readiness.
func (s *Server) Start() error {
	s.start.Do(func() {
		s.HTTPRouter.Freeze()
		for _, svc := range s.services {
			if s.startErr = svc.Start(); s.startErr != nil {
				s.Close()
				return
			}
		}
	})
	return s.startErr
}

// Ready starts a configured host, rolling back partial startup on error.
func (s *Server) Ready() (*Server, error) {
	if err := s.Start(); err != nil {
		return nil, err
	}
	return s, nil
}

// Keep upgraded sockets in the drain count until their handlers return.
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
	s.HTTPRouter.ServeHTTP(w, r.WithContext(ctx))
}

func (s *Server) drain() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.draining && s.active == 0 {
		close(s.drained)
	}
	s.draining = true
}

// SoftStop withdraws readiness, drains HTTP and upgraded connections, then
// stops dependents before their providers. HardStop can interrupt a drain.
func (s *Server) SoftStop() error {
	s.soft.Do(func() {
		s.drain()
		select {
		case <-s.drained:
		case <-s.Context.Done():
			s.softErr = s.Context.Err()
			return
		}
		for i := len(s.services) - 1; i >= 0; i-- {
			if err := s.services[i].SoftStop(); err != nil {
				s.softErr = err
				s.Close()
				return
			}
		}
		s.cleanup(false)
	})
	return s.softErr
}

func (s *Server) Shutdown(ctx context.Context) error {
	force := context.AfterFunc(ctx, s.Close)
	defer force()
	err := s.SoftStop()
	if ctx.Err() != nil {
		s.Close()
		return errors.Join(ctx.Err(), s.err)
	}
	return err
}
func (s *Server) Close() { _ = s.HardStop() }
func (s *Server) HardStop() error {
	s.drain()
	s.cleanup(true)
	return s.err
}

func (s *Server) cleanup(force bool) {
	s.finish.Do(func() {
		s.cancel()
		if force {
			for i := len(s.services) - 1; i >= 0; i-- {
				s.err = errors.Join(s.err, s.services[i].HardStop())
			}
		}
		ctx := context.WithoutCancel(s.Context)
		for i := s.closeCount; i > 0; i-- {
			s.closeEvents.Trigger(ctx, i-1)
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
	if err = s.Start(); err != nil {
		return err
	}
	log.Printf("MME %s http://%s", flags.Name(), *addr)
	return listen(ctx, *addr, s)
}

func listen(ctx context.Context, addr string, handler *Server) error {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	return handler.Serve(ctx, ln)
}

// Serve runs the fasthttp transport on a caller-supplied listener.
// Service handlers share the same static routes as the embedded HTTP handler.
func (s *Server) Serve(ctx context.Context, ln net.Listener) error {
	if err := s.Start(); err != nil {
		ln.Close()
		return err
	}
	transport := &fasthttp.Server{
		Handler:                      s.fastHandler(),
		KeepHijackedConns:            true,
		ReadTimeout:                  5 * time.Second,
		IdleTimeout:                  time.Minute,
		MaxRequestBodySize:           256 << 10,
		DisablePreParseMultipartForm: true,
		NoDefaultServerHeader:        true,
		CloseOnShutdown:              true,
	}
	// Drain handlers first, including hijacked sockets. Closing the listener
	// directly also handles cancellation before fasthttp enters its accept loop.
	stop := context.AfterFunc(ctx, func() {
		drain, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := s.Shutdown(drain); err != nil {
			log.Printf("shutdown: %v", err)
		}
	})
	defer stop()
	closeListener := context.AfterFunc(s.Context, func() { ln.Close() })
	defer closeListener()
	err := transport.Serve(ln)
	s.Close()
	drain, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if shutdownErr := transport.ShutdownWithContext(drain); shutdownErr != nil && !errors.Is(shutdownErr, net.ErrClosed) {
		return errors.Join(err, shutdownErr)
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
