package engine

import "github.com/staringfun/millsmess/pkg/ports"

// ListenNative runs the supplied transport until the Engine stops.
// Receive runs on the event loop and must copy any retained bytes.
func (s *Service) ListenNative(listener ports.Native, receive ports.FrameHandler, addresses ...string) error {
	return listener.Run(s.Context(), receive, addresses...)
}
