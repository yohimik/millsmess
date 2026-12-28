package socket

import (
	"context"
	"net/http"
	"time"

	"github.com/yohimik/millsmess/pkg/adapters/dgrrws"
	"github.com/yohimik/millsmess/pkg/ports"
)

type Stream = ports.Stream

// Gateway ties the injected listener to the service lifetime.
func (s *Service) Gateway(listener ports.Acceptor, run func(context.Context, Stream)) http.HandlerFunc {
	return listener.Accept(s.Context(), run)
}

// Probe the actual upgrade without registering a player or adding an HTTP route.
func socketProbe(path string) func(string) error {
	return func(addr string) error {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		conn, err := (dgrrws.Transport{}).Dial(ctx, "ws://"+addr+path, nil)
		if err == nil {
			conn.Close()
		}
		return err
	}
}
