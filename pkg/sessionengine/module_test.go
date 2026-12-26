package sessionengine

import (
	"testing"

	"github.com/staringfun/millsmess/pkg/session"
)

type testSession struct {
	session.Session
	initialized bool
}

func (s *testSession) Init() { s.initialized = true }

func TestSessionRegistration(t *testing.T) {
	profile := session.Profile{GameID: "counter", GameBuild: "test", SchemaHash: "0123456789abcdef0123456789abcdef", TickRate: 12, MaxPlayers: 3}
	factory := func() session.Session { return &testSession{} }
	module := Register(profile, factory)
	first, second := module.New(), module.New()
	if first == second || !first.(*testSession).initialized || module.Describe() != profile {
		t.Fatal("shared or uninitialized session")
	}
	for _, bad := range []func(){
		func() { Register(profile, nil) },
		func() { profile.SchemaHash = "bad"; Register(profile, factory) },
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Error("accepted invalid registration")
				}
			}()
			bad()
		}()
	}
}
