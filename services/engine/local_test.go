//go:build mme_dev

package engine

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/yohimik/millsmess/services/socket"
)

func TestStartAndStop(t *testing.T) {
	testRun := func(ctx context.Context, args []string) error { return run(ctx, args, testGame()) }
	ctx, cancel := context.WithCancel(t.Context())
	if testRun(ctx, []string{"-engines", "0"}) == nil || testRun(ctx, []string{"-engines", "invalid"}) == nil || testRun(ctx, []string{"-listen", "invalid"}) == nil {
		t.Fatal("invalid options accepted")
	}
	cancel()
	if _, err := Local(ctx, testGame(), 1, false, FromEnv(), socket.FromEnv()); err != context.Canceled {
		t.Fatal(err)
	}
	t.Setenv("WS_DRIVER", "unknown")
	if _, err := Local(t.Context(), testGame(), 1, false, FromEnv(), socket.FromEnv()); err == nil {
		t.Fatal("invalid driver")
	}
	t.Setenv("WS_DRIVER", "dgrr")
	live, stop := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer stop()
	check(t, testRun(live, []string{"-listen", "127.0.0.1:0", "-video"}))
	t.Setenv("MILLSMESS_ENGINE_MAX_SESSIONS", "0")
	if _, err := Local(t.Context(), testGame(), 1, false, FromEnv(), socket.FromEnv()); err == nil {
		t.Fatal("bad limit")
	}
}

func TestRegionalWebGame(t *testing.T) {
	t.Setenv("WEB_DIR", t.TempDir())
	build := func(nodes int) (http.Handler, error) {
		app, err := localGame(t.Context(), testGame(), nodes, false, FromEnv(), socket.FromEnv(), true)
		if err == nil {
			t.Cleanup(app.Close)
		}
		return app, err
	}
	if _, err := build(1); err == nil {
		t.Fatal("regional mode needs separate workers")
	}
	app, err := build(2)
	check(t, err)
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest("GET", "/regions", nil))
	var directory struct {
		DefaultID string
		Regions   []struct {
			RegionID        string
			SocketAddresses []string
		}
	}
	check(t, json.Unmarshal(rec.Body.Bytes(), &directory))
	if directory.DefaultID != "us" || len(directory.Regions) != 2 {
		t.Fatal(directory)
	}
	for i, id := range []string{"us", "eu"} {
		region := directory.Regions[i]
		if region.RegionID != id || len(region.SocketAddresses) != 1 || region.SocketAddresses[0] != "/"+id+"/" {
			t.Fatal(region)
		}
	}
}
