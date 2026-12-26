package ws

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/staringfun/millsmess/pkg/ports"
)

func TestStreamRoundTrip(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	transport := Transport{}
	server := httptest.NewServer(transport.Accept(ctx, func(ctx context.Context, s ports.Stream) {
		for range 2 {
			id, body, err := s.Read(ctx)
			if err != nil {
				t.Error(err)
				return
			}
			if err = s.Write(ctx, id, body); err != nil {
				t.Error(err)
				return
			}
		}
	}))
	defer server.Close()
	client, err := transport.Dial(ctx, "ws"+strings.TrimPrefix(server.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	for _, id := range []uint16{0, 65535} {
		if err = client.Write(ctx, id, []byte("frame")); err != nil {
			t.Fatal(err)
		}
		got, body, err := client.Read(ctx)
		if err != nil || got != id || string(body) != "frame" {
			t.Fatal(got, string(body), err)
		}
	}
}
