package socket

import (
	"context"
	"net/http"

	"github.com/staringfun/millsmess/pkg/ports"
)

type Stream = ports.Stream

// Gateway ties the injected listener to the service lifetime.
func (s *Service) Gateway(listener ports.Acceptor, run func(context.Context, Stream)) http.HandlerFunc {
	return listener.Accept(s.Context(), run)
}
