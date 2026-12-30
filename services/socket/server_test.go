package socket

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	placementhttp "github.com/yohimik/millsmess/pkg/adapters/placement"
	c "github.com/yohimik/millsmess/pkg/contracts"
)

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestSocketEnvironment(t *testing.T) {
	t.Setenv("NOTARY_AUDIENCE", "https://notary")
	t.Setenv("INSPECTOR_AUDIENCE", "https://inspector")
	t.Setenv("GAME_ORIGIN", "https://game")
	t.Setenv("WS_PATH", "/game")
	first := FromEnv()
	t.Setenv("WS_PATH", "")
	if first.NotaryAudience != "https://notary" || first.InspectorAudience != "https://inspector" ||
		first.AllowedOrigin != "https://game" || first.WSPath != "/game" || FromEnv().WSPath != "" {
		t.Fatal("incorrect Socket environment mapping")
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
	if g.verify(ctx, nil) != denied {
		t.Fatal("already connected")
	}

	t.Setenv("REGION", "us")
	t.Setenv("INSPECTOR_URL", "")
	if _, err := NewServer(ctx, FromEnv()); err == nil {
		t.Fatal("invalid url")
	}
	t.Setenv("INSPECTOR_URL", h.URL)
	t.Setenv("NOTARY_URL", h.URL)
	t.Setenv("ENGINE_URL", "ws://localhost")
	t.Setenv("WS_DRIVER", "unknown")
	if _, err := NewServer(ctx, FromEnv()); err == nil {
		t.Fatal("invalid driver")
	}
	t.Setenv("WS_DRIVER", "dgrr")
	cancelCtx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := NewServer(cancelCtx, FromEnv()); err == nil {
		t.Fatal("cancelled")
	}
	live, stop := context.WithTimeout(ctx, 100*time.Millisecond)
	defer stop()
	check(t, run(live, []string{"-listen", "127.0.0.1:0"}))
}

func TestWebSocketPath(t *testing.T) {
	cfg := Config{Region: "us", NotaryURL: "http://notary", InspectorURL: "http://inspector", EngineURL: "ws://engine"}
	for _, route := range []string{"bad", "//", "/../x", "/x?query", "/{param}"} {
		cfg.WSPath = route
		if _, err := NewServer(t.Context(), cfg); err == nil {
			t.Fatal(route)
		}
	}
	for _, route := range []string{"", "/game/play"} {
		cfg.WSPath = route
		cfg.AllowedOrigin = "https://arena.example"
		app, err := NewServer(t.Context(), cfg)
		check(t, err)
		defer app.Close()
		srv := httptest.NewServer(app)
		defer srv.Close()
		for _, origin := range []string{"", cfg.AllowedOrigin, "https://other.example"} {
			req, err := http.NewRequest(http.MethodHead, srv.URL+route, nil)
			check(t, err)
			if origin != "" {
				req.Header.Set("Origin", origin)
			}
			res, err := srv.Client().Do(req)
			check(t, err)
			res.Body.Close()
			want := ""
			if origin == cfg.AllowedOrigin {
				want = origin
			}
			if res.StatusCode != 204 || res.Header.Get("Cache-Control") != "no-store" ||
				res.Header.Get("Timing-Allow-Origin") != want || res.Header.Get("Access-Control-Allow-Origin") != want {
				t.Fatal(origin, res.Status, res.Header)
			}
		}
		t.Setenv("WS_PATH", route)
		check(t, run(t.Context(), []string{"-healthcheck", "-listen", srv.Listener.Addr().String()}))
		for _, p := range []string{route + "/other", "/healthz", "/ws", "/graphql", "/regions", "/"} {
			if route == "" && p == "/" {
				continue
			}
			r, err := http.Get(srv.URL + p)
			check(t, err)
			r.Body.Close()
			if r.StatusCode != 404 {
				t.Fatal(route, p, r.Status)
			}
		}
	}
}
