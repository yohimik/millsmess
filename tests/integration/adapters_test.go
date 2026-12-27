package integration_test

import (
	"github.com/yohimik/millsmess/pkg/adapters/dgrrws"
	"github.com/yohimik/millsmess/pkg/adapters/gcpubsub"
	"github.com/yohimik/millsmess/pkg/adapters/guestapi"
	"github.com/yohimik/millsmess/pkg/adapters/kafka"
	"github.com/yohimik/millsmess/pkg/adapters/native"
	"github.com/yohimik/millsmess/pkg/adapters/pion"
	"github.com/yohimik/millsmess/pkg/adapters/placement"
	"github.com/yohimik/millsmess/pkg/adapters/redisstore"
	"github.com/yohimik/millsmess/pkg/adapters/tcpserver"
	"github.com/yohimik/millsmess/pkg/adapters/ws"
	"github.com/yohimik/millsmess/pkg/ports"
)

// Check the assembled modules against the same service interfaces, including
// optional drivers that the example game doesn't start by default.
var (
	_ ports.Queue         = (*kafka.Queue)(nil)
	_ ports.Queue         = (*gcpubsub.Queue)(nil)
	_ ports.Handoff       = (*redisstore.Store)(nil)
	_ ports.Placement     = placement.HTTP{}
	_ ports.Admission     = placement.HTTP{}
	_ ports.Confirmations = (*placement.Engine)(nil)
	_ ports.Native        = native.Native{}
	_ ports.Native        = tcpserver.Native{}
	_ ports.Acceptor      = dgrrws.Transport{}
	_ ports.Dialer        = dgrrws.Transport{}
	_ ports.Acceptor      = ws.Transport{}
	_ ports.Dialer        = ws.Transport{}
	_ ports.GuestAPI      = guestapi.GraphQL{}
	_ ports.Media         = pion.Relay{}
)
