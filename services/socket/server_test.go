package socket

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	placementhttp "github.com/staringfun/millsmess/pkg/adapters/placement"
	c "github.com/staringfun/millsmess/pkg/contracts"
)

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestGatewayFailures(t *testing.T) {
	h := httptest.NewServer(http.NotFoundHandler())
	defer h.Close()
	if run(t.Context(), []string{"-healthcheck", "-listen", h.Listener.Addr().String()}) == nil || run(t.Context(), []string{"-healthcheck", "-listen", "invalid"}) == nil {
		t.Fatal("false readiness")
	}
	p := &peer{}
	ctx := context.WithValue(t.Context(), peerKey{}, p)
	g := &proxy{inspector: placementhttp.HTTP{Endpoint: h.URL, Client: http.DefaultClient}}
	if g.call(ctx, nil) != capacity || g.Disconnect(ctx, &c.Disconnect{}) != nil {
		t.Fatal("placement endpoint unavailable")
	}
	h.Close()
	if g.call(ctx, nil) != capacity {
		t.Fatal("connection")
	}
	p.Player = "guest"
	if g.Connect(ctx, nil) != denied {
		t.Fatal("already connected")
	}

	t.Setenv("REGION", "us")
	t.Setenv("INSPECTOR_URL", "")
	if _, err := NewServer(ctx, FromEnv()); err == nil {
		t.Fatal("invalid url")
	}
	t.Setenv("INSPECTOR_URL", h.URL)
	t.Setenv("ENGINE_URL", "ws://localhost")
	t.Setenv("WS_DRIVER", "unknown")
	if _, err := NewServer(ctx, FromEnv()); err == nil {
		t.Fatal("invalid driver")
	}
	t.Setenv("WS_DRIVER", "coder")
	cancelCtx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := NewServer(cancelCtx, FromEnv()); err == nil {
		t.Fatal("cancelled")
	}
	live, stop := context.WithTimeout(ctx, 100*time.Millisecond)
	defer stop()
	check(t, run(live, []string{"-listen", "127.0.0.1:0"}))
}
