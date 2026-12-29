package notary

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net"
	"net/http"
	"sync"
	"time"

	c "github.com/yohimik/millsmess/pkg/contracts"
	"github.com/yohimik/millsmess/pkg/ports"
)

// Guests signs temporary access and delegates registered identities to Profiles.
type Guests struct {
	EmptyHandlers
	profiles ports.Profiles
	access   connectionRepository
	key      [32]byte
	now      func() time.Time
	mu       sync.Mutex
	minute   int64
	requests map[string]int
}

func NewGuests(key [32]byte) *Guests {
	if key == [32]byte{} {
		rand.Read(key[:])
	}
	return &Guests{key: key, now: time.Now}
}

const lifetime = 7 * 24 * time.Hour

const ErrToken fault = "invalid or expired guest token"

func (g *Guests) digest(s string) string {
	h := hmac.New(sha256.New, g.key[:])
	h.Write([]byte(s))
	return base64.RawURLEncoding.EncodeToString(h.Sum(nil))
}

func (g *Guests) IssueGuestToken(ctx context.Context, _ *c.IssueGuestToken) error {
	if g.registered(ctx) {
		return denied
	}
	return ReplyIssueGuestToken(ctx, g.guest(c.PlayerID(rand.Text())))
}

type Principal = ports.Principal

func (g *Guests) VerifyToken(ctx context.Context, q *c.VerifyToken) error {
	p, expiry, err := g.parse(q.Data.Token)
	if err != nil {
		return err
	}
	player := c.PlayerID(p[1])
	guest := len(p) == 2 && p[0] == "guest"
	member := len(p) == 3 && p[0] == "member" && g.registered(ctx) && g.profiles.Active(ctx, c.ProfileID(p[1]), ports.CredentialFamilyID(p[2]))
	if (!guest && !member) || (g.access != nil && g.access.revoked(player)) {
		return ErrToken
	}
	return ReplyVerifyToken(ctx, Principal{Player: player, Expiry: expiry, Member: member})
}

func (g *Guests) allow(remote string) bool {
	host, _, _ := net.SplitHostPort(remote)
	g.mu.Lock()
	defer g.mu.Unlock()
	minute := g.now().Unix() / 60
	if g.requests == nil || minute != g.minute {
		g.minute = minute
		g.requests = make(map[string]int)
	}
	key := g.digest("rate." + host)
	if len(g.requests) >= 65536 && g.requests[key] == 0 {
		return false
	}
	g.requests[key]++
	return g.requests[key] <= 60
}

// PublicAPI keeps issuance and rate limiting in Notary. Verification stays private.
func (g *Guests) PublicAPI(api ports.GuestAPI, s *Service) http.HandlerFunc {
	return api.Handler(lifetime, func(ctx context.Context, remote string) (c.GuestAccess, error) {
		if !g.allow(remote) {
			return c.GuestAccess{}, errors.New("rate-limited")
		}
		return s.IssueGuestToken.Call(ctx, &c.IssueGuestToken{OperationName: "IssueGuestToken", Query: "mutation IssueGuestToken { issueGuestToken { playerId token expiresAt } }"})
	})
}
