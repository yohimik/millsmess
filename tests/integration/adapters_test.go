package integration_test

import (
	"github.com/staringfun/millsmess/pkg/adapters/dgrrws"
	"github.com/staringfun/millsmess/pkg/adapters/gcpubsub"
	"github.com/staringfun/millsmess/pkg/adapters/guestapi"
	"github.com/staringfun/millsmess/pkg/adapters/kafka"
	"github.com/staringfun/millsmess/pkg/adapters/native"
	"github.com/staringfun/millsmess/pkg/adapters/pion"
	"github.com/staringfun/millsmess/pkg/adapters/placement"
	"github.com/staringfun/millsmess/pkg/adapters/redisstore"
	"github.com/staringfun/millsmess/pkg/adapters/tcpserver"
	"github.com/staringfun/millsmess/pkg/adapters/ws"
	"github.com/staringfun/millsmess/pkg/ports"
)

// Check the assembled modules against the same service interfaces, including
// optional drivers that the example game doesn't start by default.
var (
	_ ports.Queue     = (*kafka.Queue)(nil)
	_ ports.Queue     = (*gcpubsub.Queue)(nil)
	_ ports.Handoff   = (*redisstore.Store)(nil)
	_ ports.Placement = placement.HTTP{}
	_ ports.Native    = native.Native{}
	_ ports.Native    = tcpserver.Native{}
	_ ports.Acceptor  = dgrrws.Transport{}
	_ ports.Dialer    = dgrrws.Transport{}
	_ ports.Acceptor  = ws.Transport{}
	_ ports.Dialer    = ws.Transport{}
	_ ports.GuestAPI  = guestapi.GraphQL{}
	_ ports.Media     = pion.Relay{}
)
