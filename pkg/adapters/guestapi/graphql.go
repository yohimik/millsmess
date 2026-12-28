// Package guestapi exposes the Notary guest endpoint over GraphQL.
package guestapi

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/graphql-go/graphql"

	"github.com/yohimik/millsmess/pkg/ports"
)

type GraphQL struct {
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
	schema := mustSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"guestTokenLifetimeSeconds": {Type: graphql.NewNonNull(graphql.Int), Resolve: func(graphql.ResolveParams) (any, error) { return int(lifetime / time.Second), nil }},
		}}),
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

type graphRequest struct{}

func mustSchema(config graphql.SchemaConfig) graphql.Schema {
	schema, err := graphql.NewSchema(config)
	if err != nil {
		panic(err)
	}
	return schema
}
