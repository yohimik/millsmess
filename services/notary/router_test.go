package notary

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yohimik/millsmess/pkg/server"
)

func TestGraphQLRoutesBySchemaName(t *testing.T) {
	const httpRoute = "POST /graphql"
	const field = "Mutation.issueGuestToken"
	denied := errors.New("field disabled")
	var calls []string
	var outcome error
	a := testRuntime(t, WithHooks(func(s *Service) {
		s.HTTP.Before(httpRoute, func(ctx context.Context) (context.Context, error) {
			calls = append(calls, "HTTP")
			return ctx, nil
		})
		s.GraphQL.Before(field, func(ctx context.Context) (context.Context, error) {
			calls = append(calls, "field")
			if server.Request(ctx).Header.Get("Deny") != "" {
				return ctx, denied
			}
			return ctx, nil
		})
		s.GraphQL.After(field, func(_ context.Context, err error) { calls = append(calls, "field done"); outcome = err })
		s.HTTP.After(httpRoute, func(context.Context, error) { calls = append(calls, "HTTP done") })
	}))
	if a.Service().GraphQL.After(field, func(context.Context, error) {}) {
		t.Fatal("registered after start")
	}
	for _, reject := range []bool{false, true} {
		calls = nil
		req := httptest.NewRequest("POST", "/graphql", strings.NewReader(`{"query":"mutation Rename { alias:issueGuestToken { token } }","operationName":"Rename"}`))
		if reject {
			req.Header.Set("Deny", "true")
		}
		w := httptest.NewRecorder()
		a.GraphQL()(w, req)
		if strings.Join(calls, ",") != "HTTP,field,field done,HTTP done" || (outcome == denied) != reject || strings.Contains(w.Body.String(), `"alias":{"token":`) == reject {
			t.Fatal(calls, outcome, w.Body.String())
		}
	}
}
