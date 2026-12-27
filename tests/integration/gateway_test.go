package integration_test

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/yohimik/millsmess/pkg/adapters/dgrrws"
	"github.com/yohimik/millsmess/services/socket"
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
	transport := dgrrws.Transport{}
	server := httptest.NewServer(s.Gateway(transport, func(ctx context.Context, stream socket.Stream) {
		_, _, err := stream.Read(ctx)
		done <- err
	}))
	defer server.Close()
	c, err := transport.Dial(ctx, "ws"+server.URL[4:], nil)
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("missing disconnect error")
		}
	case <-ctx.Done():
		t.Fatal("read remained blocked")
	}
}
