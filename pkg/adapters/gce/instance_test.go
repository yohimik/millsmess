package gce

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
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
	}{{"RUNNING", false, "/stop"}, {"TERMINATED", true, "/start"}, {"STOPPING", true, ""}, {"RUNNING", true, ""}, {"TERMINATED", false, ""}, {"error", true, ""}} {
		called := make(chan string, 1)
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if test.status == "error" {
				w.WriteHeader(403)
				return
			}
			if r.Method == "POST" {
				called <- r.URL.Path
				return
			}
			w.Write([]byte(`{"status":"` + test.status + `"}`))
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
