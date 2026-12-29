package guestapi

import (
	"context"
	"errors"
	"strings"

	"github.com/mjarkk/yarql"
	c "github.com/yohimik/millsmess/pkg/contracts"
	"github.com/yohimik/millsmess/pkg/ports"
)

type Mutation struct {
	IssueGuestToken func(*yarql.Ctx) (c.GuestAccess, error)
	RegisterGuest   func(*yarql.Ctx, c.RegisterGuestArgs) (c.GuestAccess, error)
	RegisterMember  func(*yarql.Ctx, c.RegisterMemberArgs) (c.MemberAccess, error)
	SignIn          func(*yarql.Ctx, c.SignInArgs) (c.MemberAccess, error)
	RenewCredential func(*yarql.Ctx, c.RenewCredentialArgs) (c.MemberAccess, error)
}

func member(v ports.MemberAccess, err error) (c.MemberAccess, error) {
	return c.MemberAccess{
		PlayerID: v.PlayerID, Token: v.Token, ExpiresAt: string(v.ExpiresAt),
		RenewalToken: v.RenewalToken, ClaimState: &v.ClaimState,
	}, err
}

// YarQL input strings can alias a reusable parser buffer. Give the repository
// owned values so they remain valid after the schema returns to the pool.
func optional(value *string) string {
	if value == nil {
		return ""
	}
	return strings.Clone(*value)
}

func account[In, Out any](api GraphQL, name string, resolve func(context.Context, In) (Out, error)) func(*yarql.Ctx, In) (Out, error) {
	return bind(api.Router, "Mutation."+name, func(ctx context.Context, args In) (Out, error) {
		if api.Allow != nil && !api.Allow(ctx.Value(remoteKey{}).(string)) {
			var zero Out
			return zero, errors.New("rate-limited")
		}
		return resolve(ctx, args)
	})
}

func (api GraphQL) registration(guest GuestMutation) Mutation {
	return Mutation{
		IssueGuestToken: guest.IssueGuestToken,
		RegisterGuest: account(api, "registerGuest", func(ctx context.Context, args c.RegisterGuestArgs) (c.GuestAccess, error) {
			return api.Accounts.RegisterGuest(ctx, strings.Clone(args.Username))
		}),
		RegisterMember: account(api, "registerMember", func(ctx context.Context, args c.RegisterMemberArgs) (c.MemberAccess, error) {
			r := args.Registration
			return member(api.Accounts.RegisterMember(ctx, ports.Registration{
				Username: strings.Clone(r.Username), Email: strings.Clone(r.Email), Password: strings.Clone(r.Password),
			}, optional(args.GuestToken)))
		}),
		SignIn: account(api, "signIn", func(ctx context.Context, args c.SignInArgs) (c.MemberAccess, error) {
			p := args.Proof
			return member(api.Accounts.SignIn(ctx, ports.SignInProof{Method: string(args.Method), Email: optional(p.Email), Password: optional(p.Password), Assertion: optional(p.Assertion)}))
		}),
		RenewCredential: account(api, "renewCredential", func(ctx context.Context, args c.RenewCredentialArgs) (c.MemberAccess, error) {
			return member(api.Accounts.RenewCredential(ctx, strings.Clone(args.RenewalToken)))
		}),
	}
}
