package inspector

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	c "github.com/staringfun/millsmess/pkg/contracts"
	"github.com/staringfun/millsmess/pkg/ports"
)

// Guests implements temporary access only. No account is created on issuance.
type Guests struct {
	EmptyHandlers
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

var ErrToken = errors.New("invalid or expired guest token")

func (g *Guests) digest(s string) string {
	h := hmac.New(sha256.New, g.key[:])
	h.Write([]byte(s))
	return base64.RawURLEncoding.EncodeToString(h.Sum(nil))
}
func (g *Guests) IssueGuestToken(ctx context.Context, _ *c.IssueGuestToken) error {
	id := rand.Text()
	expiry := g.now().UTC().Add(lifetime).Truncate(time.Second)
	body := "guest." + id + "." + strconv.FormatInt(expiry.Unix(), 10)
	return ReplyIssueGuestToken(ctx, c.GuestAccess{PlayerID: c.ID(id), Token: body + "." + g.digest(body), ExpiresAt: c.Timestamp(expiry.Format("2006-01-02T15:04:05.000Z"))})
}

type Principal struct {
	Player c.ID
	Expiry time.Time
}

func (g *Guests) VerifyToken(ctx context.Context, q *c.VerifyToken) error {
	p := strings.Split(q.Data.Token, ".")
	if len(p) != 4 || p[0] != "guest" || !hmac.Equal([]byte(g.digest(strings.Join(p[:3], "."))), []byte(p[3])) {
		return ErrToken
	}
	seconds, err := strconv.ParseInt(p[2], 10, 64)
	expiry := time.Unix(seconds, 0)
	if err != nil || !expiry.After(g.now()) {
		return ErrToken
	}
	return ReplyVerifyToken(ctx, Principal{c.ID(p[1]), expiry})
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

// PublicAPI keeps issuance and rate limiting in Inspector. Verification stays private.
func (g *Guests) PublicAPI(api ports.GuestAPI, s *Service) http.HandlerFunc {
	return api.Handler(lifetime, func(ctx context.Context, remote string) (c.GuestAccess, error) {
		if !g.allow(remote) {
			return c.GuestAccess{}, errors.New("rate-limited")
		}
		return s.IssueGuestToken.Call(ctx, &c.IssueGuestToken{OperationName: "IssueGuestToken", Query: "mutation IssueGuestToken { issueGuestToken { playerId token expiresAt } }"})
	})
}
