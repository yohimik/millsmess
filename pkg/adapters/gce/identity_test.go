package gce

import (
	"context"
	"errors"
	"google.golang.org/api/idtoken"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPrivateCaller(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) })
	auth := requireAccount("inspector", "socket", func(_ context.Context, token, audience string) (*idtoken.Payload, error) {
		if token == "invalid" || audience != "inspector" {
			return nil, errors.New("invalid")
		}
		return &idtoken.Payload{Issuer: "https://accounts.google.com", Claims: map[string]any{"email": token, "email_verified": true}}, nil
	})
	for token, status := range map[string]int{"": 403, "invalid": 403, "wrong": 403, "socket": 204} {
		r := httptest.NewRequest("POST", "/connections", nil)
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		auth(next).ServeHTTP(w, r)
		if w.Code != status {
			t.Fatal(token, w.Code)
		}
	}
	w := httptest.NewRecorder()
	RequireServiceAccount("inspector", "socket")(next).ServeHTTP(w, httptest.NewRequest("POST", "/connections", nil))
	if w.Code != 403 {
		t.Fatal(w.Code)
	}
	t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", t.TempDir()+"/missing.json")
	if _, err := ServiceClient(t.Context(), "https://inspector"); err == nil {
		t.Fatal("missing identity")
	}
}
