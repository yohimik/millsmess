// Package guestapi exposes the Notary guest endpoint over GraphQL.
package guestapi

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/graphql-go/graphql"

	"github.com/yohimik/millsmess/pkg/ports"
	"github.com/yohimik/millsmess/pkg/server"
)

type GraphQL struct {
	Router   *server.Router
	Accounts ports.Accounts
	Allow    func(string) bool
}

func (api GraphQL) Handler(lifetime time.Duration, issue ports.GuestHandler) http.HandlerFunc {
	text := graphql.NewNonNull(graphql.String)
	access := graphql.NewObject(graphql.ObjectConfig{Name: "GuestAccess", Fields: graphql.Fields{
		"playerId": {Type: graphql.NewNonNull(graphql.ID)}, "token": {Type: text}, "expiresAt": {Type: text},
	}})
	mutations := graphql.Fields{
		"issueGuestToken": {Type: graphql.NewNonNull(access), Resolve: func(p graphql.ResolveParams) (any, error) {
			req := p.Context.Value(graphRequest{}).(*http.Request)
			result, err := issue(p.Context, req.RemoteAddr)
			return fields(result), err
		}},
	}
	if api.Accounts != nil {
		api.registration(mutations, access)
	}
	queries := graphql.Fields{
		"guestTokenLifetimeSeconds": {Type: graphql.NewNonNull(graphql.Int), Resolve: func(graphql.ResolveParams) (any, error) { return int(lifetime / time.Second), nil }},
	}
	if api.Router == nil {
		api.Router = server.NewRouter()
	}
	api.bind("Query", queries)
	api.bind("Mutation", mutations)
	schema := mustSchema(graphql.SchemaConfig{
		Query:    graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: queries}),
		Mutation: graphql.NewObject(graphql.ObjectConfig{Name: "Mutation", Fields: mutations}),
	})

	return func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			Query, OperationName string
			Variables            map[string]any
		}
		if r.Method != "POST" || json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&q) != nil {
			http.Error(w, "invalid request", 400)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		result := graphql.Do(graphql.Params{Schema: schema, Context: context.WithValue(r.Context(), graphRequest{}, r), RequestString: q.Query, OperationName: q.OperationName, VariableValues: q.Variables})
		json.NewEncoder(w).Encode(result)
	}
}

// GraphQL validates variables and resolves aliases before dispatch. The pool key
// is the schema field, independent of the client-supplied operation name.
type resolutionKey struct{}
type resolution struct {
	params graphql.ResolveParams
	value  any
}

func (api GraphQL) bind(root string, fields graphql.Fields) {
	for field, definition := range fields {
		name := root + "." + field
		resolve := definition.Resolve
		if !api.Router.Subscribe(name, func(ctx context.Context) (context.Context, error) {
			call := ctx.Value(resolutionKey{}).(*resolution)
			params := call.params
			params.Context = ctx
			value, err := resolve(params)
			call.value = value
			return ctx, err
		}) {
			panic("GraphQL registration after startup")
		}
		definition.Resolve = func(params graphql.ResolveParams) (any, error) {
			call := &resolution{params: params}
			err := api.Router.Dispatch(context.WithValue(params.Context, resolutionKey{}, call), name)
			return call.value, err
		}
	}
}

type graphRequest struct{}

func mustSchema(config graphql.SchemaConfig) graphql.Schema {
	schema, err := graphql.NewSchema(config)
	if err != nil {
		panic(err)
	}
	return schema
}
