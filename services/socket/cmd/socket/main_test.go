package main

import (
	"net/http/httptest"
	"os"
	"testing"

	"github.com/yohimik/millsmess/services/socket"
)

func TestImageHealthcheck(t *testing.T) {
	app, err := socket.NewServer(t.Context(), socket.Config{Region: "us", NotaryURL: "http://notary", InspectorURL: "http://inspector", EngineURL: "ws://engine"})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	srv := httptest.NewServer(app)
	defer srv.Close()
	args := os.Args
	defer func() { os.Args = args }()
	os.Args = []string{"mme", "-healthcheck", "-listen", srv.Listener.Addr().String()}
	main()
}
