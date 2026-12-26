package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
)

func TestImageHealthcheck(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/healthz" {
			t.Error(r.URL.Path)
		}
	}))
	defer srv.Close()
	args := os.Args
	defer func() { os.Args = args }()
	os.Args = []string{"mme", "-healthcheck", "-listen", srv.Listener.Addr().String()}
	main()
}
