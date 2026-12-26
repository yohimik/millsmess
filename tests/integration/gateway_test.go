package integration_test

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/staringfun/millsmess/pkg/adapters/ws"
	"github.com/staringfun/millsmess/services/socket"
)

func TestAbruptDisconnect(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	s, err := socket.New(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	done := make(chan error, 1)
	server := httptest.NewServer(s.Gateway(ws.Transport{}, func(ctx context.Context, stream socket.Stream) {
		_, _, err := stream.Read(ctx)
		done <- err
	}))
	defer server.Close()
	c, _, err := websocket.Dial(ctx, "ws"+server.URL[4:], &websocket.DialOptions{Subprotocols: []string{"mme.v1"}})
	if err != nil {
		t.Fatal(err)
	}
	c.CloseNow()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("missing disconnect error")
		}
	case <-ctx.Done():
		t.Fatal("read remained blocked")
	}
}
