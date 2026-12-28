package notary

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yohimik/millsmess/pkg/adapters/guestapi"
	c "github.com/yohimik/millsmess/pkg/contracts"
)

func TestGuest(t *testing.T) {
	ctx := t.Context()
	g := NewGuests([32]byte{})
	now := time.Now()
	g.now = func() time.Time { return now }
	s, err := NewDefault(ctx, g)
	if err != nil {
		t.Fatal(err)
	}
	defer s.HardStop()
	http := g.PublicAPI(guestapi.GraphQL{}, s)
	post := func(body string) string {
		w := httptest.NewRecorder()
		http(w, httptest.NewRequest("POST", "/graphql", strings.NewReader(body)))
		return w.Body.String()
	}
	for _, body := range []string{"{", `{"query":"mutation { issueGuestToken(name: \\"x\\") { token } }"}`, `{"query":"mutation { registerMember { token } }"}`} {
		if strings.Contains(post(body), "guest.") {
			t.Fatal(body)
		}
	}
	if !strings.Contains(post(`{"query":"{ guestTokenLifetimeSeconds }"}`), "604800") {
		t.Fatal("lifetime")
	}
	const issue = `{"query":"mutation { issueGuestToken { token playerId expiresAt } }"}`
	var got struct {
		Data struct{ IssueGuestToken c.GuestAccess }
	}
	raw := post(issue)
	if err := json.Unmarshal([]byte(raw), &got); err != nil || got.Data.IssueGuestToken.PlayerID == "" {
		t.Fatal(err, raw)
	}
	grant := got.Data.IssueGuestToken
	verify := func(token string) error {
		result, err := s.VerifyToken.Call(ctx, &c.VerifyToken{Data: c.VerifyTokenData{Token: token}})
		if err == nil && result.Player != grant.PlayerID {
			t.Error("wrong principal")
		}
		return err
	}
	if verify(grant.Token) != nil || verify(grant.Token+"x") == nil || verify("invalid") == nil {
		t.Fatal("verification")
	}
	for range 59 {
		if !g.allow("192.0.2.1:99") {
			t.Fatal("early throttle")
		}
	}
	if !strings.Contains(post(issue), "rate-limited") {
		t.Fatal("throttle")
	}
	now = now.Add(lifetime)
	if verify(grant.Token) == nil || !strings.Contains(post(issue), "guest.") {
		t.Fatal("expiry")
	}
}
