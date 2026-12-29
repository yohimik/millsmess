// Package guestapi exposes Notary's GraphQL operations through YarQL.
package guestapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/mjarkk/yarql"
	"github.com/valyala/fasthttp"
	"github.com/valyala/fasthttp/fasthttpadaptor"
	c "github.com/yohimik/millsmess/pkg/contracts"
	"github.com/yohimik/millsmess/pkg/ports"
	"github.com/yohimik/millsmess/pkg/server"
)

type GraphQL struct {
	Router   *server.Router
	Accounts ports.Accounts
	Allow    func(string) bool
}

type Query struct {
	GuestTokenLifetimeSeconds func(*yarql.Ctx) (int, error)
}

type GuestMutation struct {
	IssueGuestToken func(*yarql.Ctx) (c.GuestAccess, error)
}

type remoteKey struct{}
type resolutionKey struct{}
type resolution[In, Out any] struct {
	args  In
	value Out
}

// Bind schema fields once. Aliases and operation names never select middleware.
func bind[In, Out any](r *server.Router, name string, resolve func(context.Context, In) (Out, error)) func(*yarql.Ctx, In) (Out, error) {
	if !r.Subscribe(name, func(ctx context.Context) (context.Context, error) {
		call := ctx.Value(resolutionKey{}).(*resolution[In, Out])
		value, err := resolve(ctx, call.args)
		call.value = value
		return ctx, err
	}) {
		panic("GraphQL registration after startup")
	}
	return func(ctx *yarql.Ctx, args In) (Out, error) {
		call := &resolution[In, Out]{args: args}
		err := r.Dispatch(context.WithValue(ctx.GetContext(), resolutionKey{}, call), name)
		return call.value, err
	}
}

func (api GraphQL) schema(lifetime time.Duration, issue ports.GuestHandler) *yarql.Schema {
	if api.Router == nil {
		api.Router = server.NewRouter()
	}
	life := bind(api.Router, "Query.guestTokenLifetimeSeconds", func(context.Context, struct{}) (int, error) {
		return int(lifetime / time.Second), nil
	})
	guest := bind(api.Router, "Mutation.issueGuestToken", func(ctx context.Context, _ struct{}) (c.GuestAccess, error) {
		return issue(ctx, ctx.Value(remoteKey{}).(string))
	})
	query := Query{func(ctx *yarql.Ctx) (int, error) { return life(ctx, struct{}{}) }}
	temporary := GuestMutation{func(ctx *yarql.Ctx) (c.GuestAccess, error) { return guest(ctx, struct{}{}) }}
	var mutation any = temporary
	s := yarql.NewSchema()
	s.MaxDepth = 16
	if api.Accounts != nil {
		if _, err := s.RegisterEnum(map[string]c.SignInMethod{"PASSWORD": c.SignInMethodPASSWORD, "EXTERNAL": c.SignInMethodEXTERNAL}); err != nil {
			panic(err)
		}
		mutation = api.registration(temporary)
	}
	if err := s.Parse(query, mutation, nil); err != nil {
		panic(err)
	}
	return s
}

const maxBody = 8192

type operation struct {
	Query, OperationName string
	Variables            json.RawMessage
}

// YarQL stores the parser, request context and response buffer on the schema.
// Only the immutable template is shared. Write the result before recycling it.
func (api GraphQL) executor(lifetime time.Duration, issue ports.GuestHandler) func(context.Context, string, []byte, io.Writer) bool {
	template := api.schema(lifetime, issue)
	pool := sync.Pool{New: func() any { return template.Copy() }}
	return func(ctx context.Context, remote string, body []byte, w io.Writer) bool {
		var op operation
		if len(body) > maxBody || json.Unmarshal(body, &op) != nil || op.Query == "" {
			return false
		}
		if string(op.Variables) == "null" {
			op.Variables = nil
		} else if len(op.Variables) > 0 && op.Variables[0] != '{' {
			return false
		}
		s := pool.Get().(*yarql.Schema)
		errs := s.Resolve([]byte(op.Query), yarql.ResolveOptions{
			Context:        context.WithValue(ctx, remoteKey{}, remote),
			OperatorTarget: op.OperationName, Variables: string(op.Variables),
		})
		// Every Notary operation has a non-null root field. Never send partial
		// credentials or a partially written YarQL buffer on resolution failure.
		if len(errs) != 0 {
			messages := make([]map[string]string, len(errs))
			for i, err := range errs {
				messages[i] = map[string]string{"message": err.Error()}
			}
			json.NewEncoder(w).Encode(map[string]any{"data": nil, "errors": messages})
		} else {
			w.Write(s.Result)
		}
		pool.Put(s)
		return true
	}
}

// FastHandler serves a standalone fasthttp endpoint.
func (api GraphQL) FastHandler(lifetime time.Duration, issue ports.GuestHandler) fasthttp.RequestHandler {
	execute := api.executor(lifetime, issue)
	return func(ctx *fasthttp.RequestCtx) {
		ctx.Response.Header.Set("Cache-Control", "no-store")
		ctx.SetContentType("application/json")
		if !ctx.IsPost() || !execute(ctx, ctx.RemoteAddr().String(), ctx.PostBody(), ctx) {
			ctx.Error("invalid request", http.StatusBadRequest)
		}
	}
}

// Handler implements ports.GuestAPI. Keep the middleware context and use the
// native body when served by pkg/server, with a fallback for embedded net/http.
func (api GraphQL) Handler(lifetime time.Duration, issue ports.GuestHandler) http.HandlerFunc {
	execute := api.executor(lifetime, issue)
	return func(w http.ResponseWriter, r *http.Request) {
		var body []byte
		var err error
		if fast, ok := r.Context().Value(fasthttpadaptor.RequestCtxKey).(*fasthttp.RequestCtx); ok {
			body = fast.PostBody()
		} else {
			body, err = io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		if r.Method != http.MethodPost || err != nil || !execute(r.Context(), r.RemoteAddr, body, w) {
			http.Error(w, "invalid request", http.StatusBadRequest)
		}
	}
}
