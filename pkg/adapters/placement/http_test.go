package placement

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestInvalidEndpoint(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadGateway) }))
	defer server.Close()
	for _, url := range []string{"bad://%", server.URL} {
		if _, err := (HTTP{url, http.DefaultClient}).Call(t.Context(), "connection", nil); err == nil {
			t.Fatal("accepted", url)
		}
	}
}
