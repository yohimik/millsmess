package gce

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
)

func TestPower(t *testing.T) {
	file := filepath.Join(t.TempDir(), "creds.json")
	if err := os.WriteFile(file, []byte(`{"type":"authorized_user","client_id":"test","client_secret":"test","refresh_token":"test"}`), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", file)
	vm, err := New(t.Context(), "test", "us-central1-a", "stare")
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		status string
		want   bool
		path   string
	}{{"1", false, "/resize?size=0"}, {"0", true, "/resize?size=1"}, {"1", true, ""}, {"0", false, ""}, {"error", true, ""}} {
		called := make(chan string, 1)
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if test.status == "error" {
				w.WriteHeader(403)
				return
			}
			if r.Method == "POST" {
				called <- r.URL.RequestURI()
				return
			}
			w.Write([]byte(`{"targetSize":` + test.status + `}`))
		}))
		vm.URL, vm.Client = srv.URL, srv.Client()
		err := vm.SetRunning(t.Context(), test.want)
		srv.Close()
		close(called)
		if (err != nil) != (test.status == "error") || <-called != test.path {
			t.Fatal(test, err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if vm.SetRunning(ctx, true) == nil {
		t.Fatal("cancel")
	}
	vm.URL = ":"
	if vm.SetRunning(t.Context(), true) == nil {
		t.Fatal("url")
	}
}

// Simulate multiple Inspector processes that all observed the old group
// size before the first resize reached the Compute control plane.
func TestConcurrentStaleReads(t *testing.T) {
	const replicas = 8
	var reads sync.WaitGroup
	reads.Add(replicas)
	var desired atomic.Int32
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			reads.Done()
			reads.Wait()
			w.Write([]byte(`{"targetSize":0}`))
			return
		}
		if r.Method != http.MethodPost || r.URL.RequestURI() != "/resize?size=1" {
			t.Errorf("unexpected mutation %s %s", r.Method, r.URL)
			w.WriteHeader(400)
			return
		}
		desired.Store(1)
	}))
	defer api.Close()
	var wg sync.WaitGroup
	for range replicas {
		wg.Go(func() {
			group := Instance{URL: api.URL, Client: api.Client()}
			if err := group.SetRunning(t.Context(), true); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if desired.Load() != 1 {
		t.Fatal("expected a singleton group")
	}
}

func TestCancelPendingStart(t *testing.T) {
	var target atomic.Int32
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.RequestURI() {
		case "GET /":
			// A read after resize can still reflect the former target.
			w.Write([]byte(`{"targetSize":0}`))
		case "POST /resize?size=1":
			target.Store(1)
		case "POST /resize?size=0":
			target.Store(0)
		default:
			t.Error(r.Method, r.URL)
		}
	}))
	defer api.Close()
	vm := Instance{URL: api.URL, Client: api.Client()}
	if started, err := vm.StartIfStopped(t.Context()); !started || err != nil || target.Load() != 1 {
		t.Fatal(started, err)
	}
	if err := vm.CancelStart(t.Context()); err != nil || target.Load() != 0 {
		t.Fatal("pending start retained", err)
	}
}

func TestNoAdmissionOrRestartIntoDeletingVM(t *testing.T) {
	for _, state := range []string{
		`{"targetSize":0,"currentActions":{"creating":1}}`,
		`{"targetSize":0,"currentActions":{"none":1}}`,
		`{"targetSize":0,"currentActions":{"deleting":1}}`,
		`{"targetSize":1,"currentActions":{"deleting":1}}`,
		`{"targetSize":1,"currentActions":{"none":1}}`,
		`{"targetSize":0}`,
	} {
		api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet {
				t.Error("unexpected resize", state)
			}
			w.Write([]byte(state))
		}))
		vm := Instance{URL: api.URL, Client: api.Client()}
		ready := state == `{"targetSize":1,"currentActions":{"none":1}}`
		if (vm.CheckRunning(t.Context()) == nil) != ready {
			t.Error("readiness", state)
		}
		if !ready && state != `{"targetSize":0}` {
			if started, err := vm.StartIfStopped(t.Context()); started || err == nil {
				t.Error(state)
			}
		}
		api.Close()
	}
}
