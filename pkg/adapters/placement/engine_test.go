package placement

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestEngineQueries(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /eu/capacity", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("32")) })
	mux.HandleFunc("POST /eu/placements/ok", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) })
	s := httptest.NewServer(mux)
	defer s.Close()
	ctx := t.Context()
	for _, bad := range []string{"", "%", "ftp://invalid", s.URL + "/eu"} {
		if _, err := NewEngine(bad, "us", s.Client()); err == nil {
			t.Fatal(bad)
		}
	}
	eu, err := NewEngine(s.URL+"/", "eu", s.Client())
	if err != nil {
		t.Fatal(err)
	}
	if n, err := eu.Limit(ctx); err != nil || n != 32 || eu.WaitPlaced(ctx, "ok") != nil {
		t.Fatal(n, err)
	}
	us, err := NewEngine(s.URL, "us", s.Client())
	if err != nil {
		t.Fatal(err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	for _, test := range []struct {
		e   *Engine
		ctx context.Context
	}{{us, ctx}, {eu, cancelled}, {eu, nil}} {
		if _, err := test.e.Limit(test.ctx); err == nil || test.e.WaitPlaced(test.ctx, "ok") == nil {
			t.Fatal("unexpected success")
		}
	}
}
