package guestapi

import (
	"errors"
	"net/http"

	"github.com/graphql-go/graphql"
	c "github.com/yohimik/millsmess/pkg/contracts"
	"github.com/yohimik/millsmess/pkg/ports"
)

func fields(v c.GuestAccess) map[string]any {
	return map[string]any{"playerId": string(v.PlayerID), "expiresAt": string(v.ExpiresAt), "token": v.Token}
}
func member(v ports.MemberAccess, err error) (any, error) {
	out := fields(v.GuestAccess)
	out["renewalToken"] = v.RenewalToken
	out["claimState"] = v.ClaimState
	return out, err
}

func (api GraphQL) registration(m graphql.Fields, guest *graphql.Object) {
	text := graphql.NewNonNull(graphql.String)
	account := graphql.NewObject(graphql.ObjectConfig{Name: "MemberAccess", Fields: graphql.Fields{
		"playerId": {Type: graphql.NewNonNull(graphql.ID)}, "token": {Type: text}, "expiresAt": {Type: text}, "renewalToken": {Type: text}, "claimState": {Type: graphql.String},
	}})
	input := graphql.NewInputObject(graphql.InputObjectConfig{Name: "MemberRegistrationInput", Fields: graphql.InputObjectConfigFieldMap{"username": {Type: text}, "email": {Type: text}, "password": {Type: text}}})
	proof := graphql.NewInputObject(graphql.InputObjectConfig{Name: "SignInProof", Fields: graphql.InputObjectConfigFieldMap{"email": {Type: graphql.String}, "password": {Type: graphql.String}, "assertion": {Type: graphql.String}}})
	method := graphql.NewEnum(graphql.EnumConfig{Name: "SignInMethod", Values: graphql.EnumValueConfigMap{"PASSWORD": {Value: "PASSWORD"}, "EXTERNAL": {Value: "EXTERNAL"}}})
	add := func(name string, output *graphql.Object, args graphql.FieldConfigArgument, resolve graphql.FieldResolveFn) {
		m[name] = &graphql.Field{Type: graphql.NewNonNull(output), Args: args, Resolve: func(p graphql.ResolveParams) (any, error) {
			if api.Allow != nil && !api.Allow(p.Context.Value(graphRequest{}).(*http.Request).RemoteAddr) {
				return nil, errors.New("rate-limited")
			}
			return resolve(p)
		}}
	}
	add("registerGuest", guest, graphql.FieldConfigArgument{"username": {Type: text}}, func(p graphql.ResolveParams) (any, error) {
		v, err := api.Accounts.RegisterGuest(p.Context, p.Args["username"].(string))
		return fields(v), err
	})
	add("registerMember", account, graphql.FieldConfigArgument{"registration": {Type: graphql.NewNonNull(input)}, "guestToken": {Type: graphql.String}}, func(p graphql.ResolveParams) (any, error) {
		data := p.Args["registration"].(map[string]any)
		token, _ := p.Args["guestToken"].(string)
		return member(api.Accounts.RegisterMember(p.Context, ports.Registration{Username: data["username"].(string), Email: data["email"].(string), Password: data["password"].(string)}, token))
	})
	add("signIn", account, graphql.FieldConfigArgument{"method": {Type: graphql.NewNonNull(method)}, "proof": {Type: graphql.NewNonNull(proof)}}, func(p graphql.ResolveParams) (any, error) {
		data := p.Args["proof"].(map[string]any)
		email, _ := data["email"].(string)
		password, _ := data["password"].(string)
		assertion, _ := data["assertion"].(string)
		return member(api.Accounts.SignIn(p.Context, ports.SignInProof{Method: p.Args["method"].(string), Email: email, Password: password, Assertion: assertion}))
	})
	add("renewCredential", account, graphql.FieldConfigArgument{"renewalToken": {Type: text}}, func(p graphql.ResolveParams) (any, error) {
		return member(api.Accounts.RenewCredential(p.Context, p.Args["renewalToken"].(string)))
	})
}
