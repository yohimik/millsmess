//go:build mme_dev

package engine

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"sync"
	"time"

	"github.com/staringfun/millsmess/internal/server"
	"github.com/staringfun/millsmess/pkg/adapters/pion"
	c "github.com/staringfun/millsmess/pkg/contracts"
	"github.com/staringfun/millsmess/pkg/ports"
	"github.com/staringfun/millsmess/pkg/sessionengine"
	"github.com/staringfun/millsmess/services/inspector"
	"github.com/staringfun/millsmess/services/socket"
)

func configure(flags *flag.FlagSet, ctx context.Context, module sessionengine.Module) func() (*server.Server, error) {
	nodes := flags.Int("engines", 2, "independent in-process Engine workers")
	video := flags.Bool("video", false, "allow optional WebRTC video chat")
	return func() (*server.Server, error) { return Local(ctx, module, *nodes, *video, FromEnv(), socket.FromEnv()) }
}

type admission struct {
	message  *c.SyncRoomMember
	receiver *Service
}

// localNode uses typed handlers without an external queue or handoff store.
type localNode struct {
	svc *Service
	*node
	pending *sync.Map
}

func (n *localNode) PlaceSession(ctx context.Context, m *c.PlaceSession) error {
	return n.runner.Allocate(string(m.Data.RoomID), m.Data.SessionID, int(m.Data.Profile.MaxPlayers))
}

func (n *localNode) SyncRoomMember(ctx context.Context, m *c.SyncRoomMember) error {
	if m.Data.Action == "leave" {
		n.runner.CloseSession(m)
		return nil
	}
	if err := n.runner.Move(m); err != nil {
		return err
	}
	key := string(m.Data.ConnectionID)
	record := &admission{m, n.svc}
	n.pending.Store(key, record)
	time.AfterFunc(10*time.Second, func() { n.pending.CompareAndDelete(key, record) })
	return nil
}

type localCommands struct{ svc *Service }

func (q localCommands) PlaceSession(ctx context.Context, m *c.PlaceSession) error {
	return q.svc.PlaceSession.Publish(ctx, m)
}

func (q localCommands) SyncRoomMember(ctx context.Context, m *c.SyncRoomMember) error {
	return q.svc.SyncRoomMember.Publish(ctx, m)
}

// Local is compiled only for the in-process developer build.
func Local(ctx context.Context, module sessionengine.Module, n int, video bool, cfg Config, web socket.Config) (*server.Server, error) {
	if n < 1 || n > 64 {
		return nil, errors.New("engines must be between 1 and 64")
	}
	if err := module.Describe().Validate(); err != nil {
		return nil, err
	}
	limit, err := cfg.sessionLimit()
	if err != nil {
		return nil, err
	}
	var media ports.Media
	if video {
		media = pion.Relay{}
	}
	pool := sessionengine.NewPool(module, media)
	s := server.New(ctx)
	var pending sync.Map
	targets := make([]inspector.Target, 0, n)
	for i := range n {
		id := fmt.Sprintf("node-%d", i+1)
		runner := pool.NewWorker(id, limit)
		handler := &localNode{node: &node{runner: runner}, pending: &pending}
		svc, err := New(s.Context, handler)
		if err != nil {
			s.Close()
			return nil, err
		}
		handler.svc = svc
		s.OnClose(svc.Stop)
		go runner.Run(svc.Context())
		targets = append(targets, inspector.Target{ID: id, Commands: localCommands{svc}, Limit: func(context.Context) (int, error) { return limit, nil }})
	}
	lobby, api, stop, err := inspector.NewLobby(s.Context, inspector.NewGuests([32]byte{}), module.Describe(), "local", video, 12, targets)
	if err != nil {
		s.Close()
		return nil, err
	}
	s.OnClose(stop)
	edge, err := socket.Local(s.Context, web, lobby, api, func(ctx context.Context, conn ports.Stream, key, ticket string) {
		if v, ok := pending.LoadAndDelete(key); ok {
			record := v.(*admission)
			pool.Serve(ctx, record.receiver, conn, ticket, record.message)
		}
	})
	if err != nil {
		s.Close()
		return nil, err
	}
	s.OnClose(edge.Close)
	s.Handle("/", edge)
	return s, nil
}
