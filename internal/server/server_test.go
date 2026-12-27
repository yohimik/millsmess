package server

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

type lifecycle struct {
	soft          chan struct{}
	err           error
	stops, forced atomic.Int32
}

func (l *lifecycle) SoftShutdown() error { close(l.soft); return l.err }
func (l *lifecycle) HardShutdown() error { l.forced.Add(1); return nil }
func (l *lifecycle) Stop()               { l.stops.Add(1) }

func TestDrain(t *testing.T) {
	for _, mode := range []string{"graceful", "timeout", "force", "failed-hook"} {
		t.Run(mode, func(t *testing.T) {
			parent := New(t.Context())
			child := New(parent.Context)
			l := &lifecycle{soft: make(chan struct{})}
			if mode == "failed-hook" {
				l.err = errors.New("fail")
			}
			child.Manage(l)
			parent.Manage(child)
			started, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
			parent.HandleFunc("GET /active", func(_ http.ResponseWriter, r *http.Request) {
				close(started)
				select {
				case <-release:
				case <-r.Context().Done():
				}
			})
			go func() {
				defer close(done)
				parent.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/active", nil))
			}()
			<-started
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel()
			result := make(chan error, 1)
			go func() { result <- parent.Shutdown(ctx) }()
			<-l.soft
			w := httptest.NewRecorder()
			parent.ServeHTTP(w, httptest.NewRequest("GET", "/active", nil))
			if w.Code != 503 {
				t.Fatal("admitted while draining")
			}
			switch mode {
			case "graceful":
				close(release)
			case "timeout":
				cancel()
			case "force":
				parent.Close()
			}
			err := <-result
			<-done
			parent.Close()
			if mode == "graceful" {
				if err != nil || l.stops.Load() != 1 || l.forced.Load() != 0 {
					t.Fatal("unexpected force", err)
				}
			} else if l.forced.Load() != 1 || l.stops.Load() != 0 || mode == "timeout" && !errors.Is(err, context.Canceled) || mode == "failed-hook" && err != l.err {
				t.Fatal("incorrect shutdown", err)
			}
		})
	}
}
