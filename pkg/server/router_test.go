package server

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

func TestHTTPMiddleware(t *testing.T) {
	type key struct{}
	const pattern = "GET /rooms/{room}"
	router := NewHTTPRouter()
	denied := errors.New("denied")
	var calls []string
	var outcome error
	router.Before(pattern, func(ctx context.Context) (context.Context, error) {
		calls = append(calls, "before")
		room := Request(ctx).PathValue("room")
		if room == "private" {
			return nil, denied
		}
		return context.WithValue(ctx, key{}, room), nil
	})
	router.After(pattern, func(ctx context.Context, err error) {
		outcome = err
		calls = append(calls, "after")
	})
	h := func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Context().Value(key{}).(string))
		w.WriteHeader(http.StatusAccepted)
	}
	if router.After(pattern, nil) || router.HandleFunc(pattern, nil) || router.Handle(pattern, nil) || !router.HandleFunc(pattern, h) {
		t.Fatal("registration")
	}
	for _, tc := range []struct {
		path   string
		status int
		calls  []string
		err    error
	}{
		{"/rooms/us", 202, []string{"before", "us", "after"}, nil},
		{"/rooms/private", 403, []string{"before", "after"}, denied},
		{"/missing", 404, nil, nil},
	} {
		outcome = nil
		calls = nil
		out := httptest.NewRecorder()
		router.ServeHTTP(out, httptest.NewRequest("GET", tc.path, nil))
		if out.Code != tc.status || !slices.Equal(calls, tc.calls) || outcome != tc.err {
			t.Fatal(tc.path, out.Code, calls, outcome)
		}
	}
	if router.HandleFunc("GET /late", h) || router.Before(pattern, func(ctx context.Context) (context.Context, error) { return ctx, nil }) {
		t.Fatal("late listener")
	}
	out := httptest.NewRecorder()
	router.ServeHTTP(out, httptest.NewRequest("GET", "/late", nil))
	if out.Code != http.StatusNotFound {
		t.Fatal("rejected listener installed a route", out.Code)
	}
}
