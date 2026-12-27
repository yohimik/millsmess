package placement

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestInvalidEndpoint(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadGateway) }))
	defer server.Close()
	for _, url := range []string{"bad://%", server.URL} {
		if _, err := (HTTP{url, http.DefaultClient}).Watch(t.Context(), nil); err == nil {
			t.Fatal("accepted admission", url)
		}
		if _, err := (HTTP{url, http.DefaultClient}).Call(t.Context(), "connection", nil); err == nil {
			t.Fatal("accepted", url)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := (HTTP{server.URL, http.DefaultClient}).Watch(ctx, nil); err == nil {
		t.Fatal("cancelled admission")
	}
}
