package notary

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	c "github.com/yohimik/millsmess/pkg/contracts"
	"github.com/yohimik/millsmess/pkg/ports"
)

type profilesStub struct {
	offline, blocked bool
	claimed          c.PlayerID
	grant            ports.MemberGrant
}

func (p *profilesStub) Available(context.Context) bool { return !p.offline }
func (p *profilesStub) RegisterGuest(_ context.Context, s string) (c.PlayerID, error) {
	return c.PlayerID(s), nil
}
func (p *profilesStub) RegisterMember(_ context.Context, r ports.Registration, g c.PlayerID) (ports.MemberGrant, error) {
	p.claimed = g
	if r.Email != "x@example.com" {
		return ports.MemberGrant{}, errors.New("invalid")
	}
	return p.grant, nil
}
func (p *profilesStub) Active(_ context.Context, profile c.ProfileID, family ports.CredentialFamilyID) bool {
	return profile == p.grant.Profile && family == p.grant.Family && !p.blocked
}
func (p *profilesStub) SignIn(_ context.Context, s ports.SignInProof) (ports.MemberGrant, error) {
	if s.Method != "PASSWORD" || s.Password != "example" {
		return ports.MemberGrant{}, denied
	}
	return p.grant, nil
}
func (p *profilesStub) Renew(_ context.Context, g ports.MemberGrant) (ports.MemberGrant, error) {
	if g != p.grant {
		return ports.MemberGrant{}, denied
	}
	p.grant.Rotation = "second"
	return p.grant, nil
}

func TestAccounts(t *testing.T) {
	p := &profilesStub{grant: ports.MemberGrant{Profile: "member1", Family: "a", Rotation: "first"}}
	a := testRuntime(t, WithProfiles(p), WithHooks())
	ctx := t.Context()
	handler := a.GraphQL()
	post := func(query string, vars map[string]string, success bool) map[string]string {
		t.Helper()
		var reply struct {
			Data   struct{ Result map[string]string }
			Errors []any
		}
		body, _ := json.Marshal(map[string]any{"query": "mutation " + query, "variables": vars})
		w := httptest.NewRecorder()
		handler(w, httptest.NewRequest("POST", "/graphql", strings.NewReader(string(body))))
		check(t, json.Unmarshal(w.Body.Bytes(), &reply))
		if (len(reply.Errors) == 0) != success {
			t.Fatalf("unexpected result for %s", query)
		}
		return reply.Data.Result
	}
	verify := func(token string) bool {
		_, err := a.Verify(ctx, &c.VerifyToken{Version: c.ProtocolVersion, Type: c.MessageTypeVerifyToken, Data: c.VerifyTokenData{Token: token}})
		return err == nil
	}
	const register = `($token:String){result:registerMember(registration:{username:"x",email:"x@example.com",password:"example"},guestToken:$token){playerId token renewalToken}}`
	const guest = `{result:registerGuest(username:"visitor"){playerId token}}`
	const temporary = `{result:issueGuestToken{token}}`
	const signin = `{result:signIn(method:PASSWORD,proof:{email:"x@example.com",password:"example"}){token}}`
	const renew = `($token:String!){result:renewCredential(renewalToken:$token){renewalToken token}}`
	post(temporary, nil, false)
	post(`{result:registerGuest(username:"bad.id"){token}}`, nil, false)
	post(strings.Replace(guest, "visitor", "", 1), nil, false)
	g := post(guest, nil, true)
	if !verify(g["token"]) {
		t.Fatal("registered guest refused")
	}
	post(register, map[string]string{"token": "bad"}, false)
	post(strings.Replace(register, "x@example.com", "bad", 1), nil, false)
	m := post(register, map[string]string{"token": g["token"]}, true)
	if p.claimed != "visitor" || !verify(m["token"]) || verify(m["renewalToken"]) {
		t.Fatal("claim or purpose")
	}
	post(signin, nil, true)
	post(renew, map[string]string{"token": m["token"]}, false)
	args := map[string]string{"token": m["renewalToken"]}
	n := post(renew, args, true)
	if n["renewalToken"] == args["token"] {
		t.Fatal("renewal not rotated")
	}
	post(renew, args, false)
	p.blocked = true
	if verify(m["token"]) {
		t.Fatal("blocked")
	}
	p.offline = true
	if verify(m["token"]) || !verify(post(temporary, nil, true)["token"]) {
		t.Fatal("degraded identity")
	}
	post(register, nil, false)
	post(signin, nil, false)
	post(guest, nil, false)
	for range 60 {
		a.allow("192.0.2.1:99")
	}
	post(guest, nil, false)
}

func TestPrivateVerification(t *testing.T) {
	a := testRuntime(t)
	for _, raw := range []string{"{", "{}"} {
		w := httptest.NewRecorder()
		a.verify(w, httptest.NewRequest("POST", "/verify", strings.NewReader(raw)))
		if w.Code < 400 {
			t.Fatal(w.Code)
		}
	}
	t.Setenv("REGION_DIRECTORY", "{}")
	if _, err := NewServer(t.Context()); err == nil {
		t.Fatal("accepted empty directory")
	}
	t.Setenv("REGION_DIRECTORY", `{"directoryRevision":1,"regions":[{"regionId":"us","socketAddresses":["/"]}]}`)
	t.Setenv("AUTH_SIGNING_KEY", strings.Repeat("12", 32))
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := NewServer(ctx); err == nil {
		t.Fatal("cancelled")
	}
}

func TestAccountInputVariables(t *testing.T) {
	p := &profilesStub{grant: ports.MemberGrant{Profile: "member1", Family: "a", Rotation: "first"}}
	a := testRuntime(t, WithProfiles(p))
	for _, body := range []string{
		`{"query":"mutation Register($input:MemberRegistrationInput!){result:registerMember(registration:$input){token}}","variables":{"input":{"username":"x","email":"x@example.com","password":"example"}}}`,
		`{"query":"mutation Login($method:SignInMethod!,$proof:SignInProof!){result:signIn(method:$method,proof:$proof){token}}","variables":{"method":"PASSWORD","proof":{"email":"x@example.com","password":"example"}}}`,
	} {
		w := httptest.NewRecorder()
		a.GraphQL()(w, httptest.NewRequest("POST", "/graphql", strings.NewReader(body)))
		var reply struct {
			Data   struct{ Result c.GuestAccess }
			Errors []any
		}
		check(t, json.Unmarshal(w.Body.Bytes(), &reply))
		if len(reply.Errors) > 0 || reply.Data.Result.Token == "" {
			t.Fatal("account input variables", reply.Errors)
		}
	}
}
