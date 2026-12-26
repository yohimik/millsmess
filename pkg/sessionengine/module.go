package sessionengine

import (
	"github.com/staringfun/millsmess/pkg/session"
)

// Module is an immutable build-time registration for one native game build.
type Module struct {
	profile session.Profile
	factory func() session.Session
}

// Register links a game factory without constructing a shared session.
func Register(profile session.Profile, factory func() session.Session) Module {
	if err := profile.Validate(); err != nil {
		panic(err)
	}
	if factory == nil {
		panic("nil game session factory")
	}
	return Module{profile, factory}
}

func (m Module) Describe() session.Profile { return m.profile }

// NewRunner initializes a fresh session and runs it one step at a time.
func (m Module) NewRunner() *Runner { return New(m.factory()) }

// New returns an initialized game for callers that drive callbacks directly.
func (m Module) New() session.Session {
	s := m.factory()
	s.Init()
	return s
}
