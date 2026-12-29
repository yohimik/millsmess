package ports

import (
	"context"
	c "github.com/yohimik/millsmess/pkg/contracts"
)

// Profiles is the optional private account repository used by Notary.
// Implementations validate proofs, own durable identities and atomically rotate
// renewal identifiers. Neither profile tokens nor signing keys cross this port.
type Profiles interface {
	Available(context.Context) bool
	RegisterGuest(context.Context, string) (c.PlayerID, error)
	RegisterMember(context.Context, Registration, c.PlayerID) (MemberGrant, error)
	SignIn(context.Context, SignInProof) (MemberGrant, error)
	Renew(context.Context, MemberGrant) (MemberGrant, error)
	Active(context.Context, c.ProfileID, CredentialFamilyID) bool
}
type Registration struct{ Username, Email, Password string }
type SignInProof struct{ Method, Email, Password, Assertion string }
type CredentialFamilyID string
type CredentialRotationID string

type MemberGrant struct {
	Profile    c.ProfileID
	Family     CredentialFamilyID
	Rotation   CredentialRotationID
	ClaimState string
}
type MemberAccess struct {
	c.GuestAccess
	RenewalToken, ClaimState string
}

// Accounts exposes only the public authentication operations to the GraphQL adapter.
type Accounts interface {
	RegisterGuest(context.Context, string) (c.GuestAccess, error)
	RegisterMember(context.Context, Registration, string) (MemberAccess, error)
	SignIn(context.Context, SignInProof) (MemberAccess, error)
	RenewCredential(context.Context, string) (MemberAccess, error)
}
