package engine

import "github.com/staringfun/millsmess/pkg/ports"

// ListenNative runs the supplied transport until the Engine stops.
// Receive must avoid blocking and copy any bytes it retains.
func (s *Service) ListenNative(listener ports.Native, receive ports.FrameHandler, addresses ...string) error {
	return listener.Run(s.Context(), receive, addresses...)
}
