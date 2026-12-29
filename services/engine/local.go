//go:build mme_dev

package engine

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"sync"
	"time"

	c "github.com/yohimik/millsmess/pkg/contracts"
	"github.com/yohimik/millsmess/pkg/ports"
	"github.com/yohimik/millsmess/pkg/server"
	"github.com/yohimik/millsmess/pkg/sessionengine"
	"github.com/yohimik/millsmess/services/inspector"
	"github.com/yohimik/millsmess/services/notary"
	"github.com/yohimik/millsmess/services/socket"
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
	*worker
	pending *sync.Map
}

func (n *localNode) PlaceSession(ctx context.Context, m *c.PlaceSession) error {
	return n.Allocate(m.Data.RoomID, m.Data.SessionID, int(m.Data.Profile.MaxPlayers))
}

func (n *localNode) SyncRoomMember(ctx context.Context, m *c.SyncRoomMember) error {
	if m.Data.Action == "leave" {
		n.CloseSession(m)
		return nil
	}
	if err := n.Move(m); err != nil {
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
	s := server.New(ctx)
	video = video || module.Describe().Encoding() == "binary"
	pool := newPool(module, nil)
	var pending sync.Map
	targets := make([]inspector.Target, 0, n)
	for i := range n {
		id := c.EngineID(fmt.Sprintf("node-%d", i+1))
		runner := pool.newWorker(id, limit)
		if i == 0 && video {
			runner.open = func(context.Context) error {
				if cfg.ICEAddr == "" {
					cfg.ICEAddr = ":0"
				}
				media, err := cfg.openMedia(s)
				pool.media = media
				return err
			}
		}
		handler := &localNode{worker: runner, pending: &pending}
		svc, err := NewDefault(s.Context, handler, cfg.Hooks...)
		if err != nil {
			s.Close()
			return nil, err
		}
		handler.svc = svc
		s.Manage(svc)
		targets = append(targets, inspector.Target{ID: id, Commands: localCommands{svc}, Limit: func(context.Context) (int, error) { return limit, nil }})
	}
	authority, err := notary.NewAuthority(s.Context, [32]byte{})
	if err != nil {
		s.Close()
		return nil, err
	}
	s.Manage(authority.Service())
	lobby, err := inspector.NewLobby(s.Context, module.Describe(), "local", video, 12, targets)
	if err != nil {
		s.Close()
		return nil, err
	}
	s.Manage(lobby.Service())
	edge, err := socket.Local(s.Context, web, lobby, authority, func(ctx context.Context, conn ports.Stream, key, ticket string) {
		if v, ok := pending.LoadAndDelete(key); ok {
			record := v.(*admission)
			pool.Serve(ctx, record.receiver, conn, ticket, record.message)
		}
	})
	if err != nil {
		s.Close()
		return nil, err
	}
	s.Manage(edge)
	s.Handle("GET /ping", authority.GraphQL())
	s.Handle("POST /graphql", authority.GraphQL())
	if dir := os.Getenv("WEB_DIR"); dir != "" {
		s.Handle("GET /regions", authority.LocalDirectory("/us/"))
		s.Handle("GET /us/", http.StripPrefix("/us", edge))
		s.Handle("GET /", http.FileServer(http.Dir(dir)))
	} else {
		s.Handle("GET /regions", authority.LocalDirectory("/"))
		s.Handle("/", edge)
	}
	return s.Ready()
}
