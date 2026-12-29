package notary

import (
	"context"
	"crypto/hmac"
	"strconv"
	"strings"
	"time"

	c "github.com/yohimik/millsmess/pkg/contracts"
	"github.com/yohimik/millsmess/pkg/ports"
)

// WithProfiles enables registration and member access in installations with
// a durable identity provider. A nil repository keeps temporary guest mode.
func WithProfiles(p ports.Profiles) Option { return func(a *Authority) { a.profiles = p } }

func (g *Guests) registered(ctx context.Context) bool {
	return g.profiles != nil && g.profiles.Available(ctx)
}

func (g *Guests) token(subject string, life time.Duration) (string, c.Timestamp) {
	expiry := g.now().UTC().Add(life).Truncate(time.Second)
	body := subject + "." + strconv.FormatInt(expiry.Unix(), 10)
	return body + "." + g.digest(body), c.Timestamp(expiry.Format("2006-01-02T15:04:05.000Z"))
}

func (g *Guests) parse(raw string) ([]string, time.Time, error) {
	parts := strings.Split(raw, ".")
	if len(parts) < 4 || parts[1] == "" || !hmac.Equal([]byte(g.digest(strings.Join(parts[:len(parts)-1], "."))), []byte(parts[len(parts)-1])) {
		return nil, time.Time{}, ErrToken
	}
	sec, err := strconv.ParseInt(parts[len(parts)-2], 10, 64)
	expiry := time.Unix(sec, 0)
	if err != nil || !expiry.After(g.now()) {
		return nil, time.Time{}, ErrToken
	}
	return parts[:len(parts)-2], expiry, nil
}

func (g *Guests) guest(player c.PlayerID) c.GuestAccess {
	token, expires := g.token("guest."+string(player), lifetime)
	return c.GuestAccess{PlayerID: player, Token: token, ExpiresAt: expires}
}

func (g *Guests) RegisterGuest(ctx context.Context, username string) (c.GuestAccess, error) {
	if !g.registered(ctx) {
		return c.GuestAccess{}, denied
	}
	player, err := g.profiles.RegisterGuest(ctx, username)
	if err != nil || !validID(player) {
		return c.GuestAccess{}, denied
	}
	return g.guest(player), nil
}

func validID[T ~string](id T) bool {
	if id == "" || len(id) > 128 {
		return false
	}
	for i, r := range id {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || i > 0 && (r == '_' || r == '-') {
			continue
		}
		return false
	}
	return true
}

func (g *Guests) member(grant ports.MemberGrant, err error) (ports.MemberAccess, error) {
	if err != nil || !validID(grant.Profile) || !validID(grant.Family) || !validID(grant.Rotation) {
		return ports.MemberAccess{}, denied
	}
	identity := string(grant.Profile) + "." + string(grant.Family)
	token, expires := g.token("member."+identity, time.Hour)
	renewal, _ := g.token("renewal."+identity+"."+string(grant.Rotation), 30*24*time.Hour)
	return ports.MemberAccess{GuestAccess: c.GuestAccess{PlayerID: c.PlayerID(grant.Profile), Token: token, ExpiresAt: expires}, RenewalToken: renewal, ClaimState: grant.ClaimState}, nil
}

func (g *Guests) RegisterMember(ctx context.Context, in ports.Registration, guestToken string) (ports.MemberAccess, error) {
	if !g.registered(ctx) {
		return ports.MemberAccess{}, denied
	}
	var guest c.PlayerID
	if guestToken != "" {
		p, _, err := g.parse(guestToken)
		if err != nil || len(p) != 2 || p[0] != "guest" {
			return ports.MemberAccess{}, ErrToken
		}
		guest = c.PlayerID(p[1])
		if g.access.revoked(guest) {
			return ports.MemberAccess{}, ErrToken
		}
	}
	return g.member(g.profiles.RegisterMember(ctx, in, guest))
}

func (g *Guests) SignIn(ctx context.Context, in ports.SignInProof) (ports.MemberAccess, error) {
	if !g.registered(ctx) {
		return ports.MemberAccess{}, denied
	}
	return g.member(g.profiles.SignIn(ctx, in))
}

func (g *Guests) RenewCredential(ctx context.Context, token string) (ports.MemberAccess, error) {
	p, _, err := g.parse(token)
	if err != nil || len(p) != 4 || p[0] != "renewal" || !g.registered(ctx) {
		return ports.MemberAccess{}, ErrToken
	}
	previous := ports.MemberGrant{Profile: c.ProfileID(p[1]), Family: ports.CredentialFamilyID(p[2]), Rotation: ports.CredentialRotationID(p[3])}
	next, err := g.profiles.Renew(ctx, previous)
	if next.Profile != previous.Profile || next.Family != previous.Family || next.Rotation == previous.Rotation {
		return ports.MemberAccess{}, ErrToken
	}
	return g.member(next, err)
}
