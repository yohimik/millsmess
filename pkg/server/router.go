package server

import (
	"context"
	"net/http"

	"github.com/yohimik/kit/pkg/pubsub"
)

// Router dispatches one HTTP pattern or GraphQL root field per call.
// The operation and both middleware chains share one private static pool.
type Router struct{ events pubsub.Poolx }
type phase uint8

const (
	before phase = iota
	handle
	after
)

type route struct {
	phase phase
	name  string
}
type resultKey struct{}
type result struct{ err error }
type Middleware func(context.Context) (context.Context, error)

func NewRouter() *Router {
	return &Router{events: pubsub.NewStaticPool(pubsub.StaticPoolOptions{})}
}

// Freeze triggers Kit's first dispatch at startup, even before the first request.
// The private key matches no route, so no middleware runs.
func (r *Router) Freeze() { r.events.Trigger(context.Background(), struct{}{}) }
func (r *Router) Before(name string, h Middleware) bool {
	return r.events.Subscribe(route{before, name}, pubsub.HandlerFunc(h))
}
func (r *Router) Subscribe(name string, h Middleware) bool {
	return r.events.Subscribe(route{handle, name}, pubsub.HandlerFunc(h))
}
func (r *Router) After(name string, h func(context.Context, error)) bool {
	if h == nil {
		return false
	}
	return r.events.Subscribe(route{after, name}, pubsub.HandlerFunc(func(ctx context.Context) (context.Context, error) {
		h(ctx, ctx.Value(resultKey{}).(result).err)
		return ctx, nil
	}))
}

// Dispatch preserves the last usable context on rejection. Observers run even
// on a refused request and cannot change an already streamed HTTP response.
func (r *Router) Dispatch(ctx context.Context, name string) error {
	var err error
	for _, stage := range []phase{before, handle} {
		var next context.Context
		next, err = r.events.Trigger(ctx, route{stage, name})
		if next != nil {
			ctx = next
		}
		if err != nil {
			break
		}
	}
	r.events.Trigger(context.WithValue(ctx, resultKey{}, result{err}), route{after, name})
	return err
}

// HTTPRouter uses ServeMux for method/path matching and path parameters only.
// Pass the original writer through so WebSocket upgrades and flushing still work.
type HTTPRouter struct {
	*Router
	mux *http.ServeMux
}
type requestKey struct{}
type exchange struct {
	w   http.ResponseWriter
	req *http.Request
}

func NewHTTPRouter() *HTTPRouter { return &HTTPRouter{Router: NewRouter(), mux: http.NewServeMux()} }
func Request(ctx context.Context) *http.Request {
	e, _ := ctx.Value(requestKey{}).(exchange)
	return e.req
}

type streamRoute struct{ http.Handler }

// HandleStream marks a one-way HTTP response that should end on peer disconnect.
func (r *HTTPRouter) HandleStream(pattern string, h http.Handler) bool {
	return r.handle(pattern, h, true)
}

func (r *HTTPRouter) Handle(pattern string, h http.Handler) bool {
	return r.handle(pattern, h, false)
}

func (r *HTTPRouter) handle(pattern string, h http.Handler, stream bool) bool {
	// Kit owns registration and sealing. Only publish accepted routes to ServeMux.
	if h == nil || !r.Subscribe(pattern, func(ctx context.Context) (context.Context, error) {
		e := ctx.Value(requestKey{}).(exchange)
		h.ServeHTTP(e.w, e.req.WithContext(ctx))
		return ctx, nil
	}) {
		return false
	}
	dispatch := http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		ctx := context.WithValue(req.Context(), requestKey{}, exchange{w, req})
		if err := r.Dispatch(ctx, pattern); err != nil {
			http.Error(w, "forbidden", http.StatusForbidden)
		}
	})
	if stream {
		r.mux.Handle(pattern, streamRoute{dispatch})
	} else {
		r.mux.Handle(pattern, dispatch)
	}
	return true
}
func (r *HTTPRouter) HandleFunc(pattern string, h http.HandlerFunc) bool {
	return h != nil && r.Handle(pattern, h)
}
func (r *HTTPRouter) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	r.mux.ServeHTTP(w, req)
}
