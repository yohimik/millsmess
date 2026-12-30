//go:build mme_dev

package engine

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/yohimik/kit/pkg/config"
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
	regional := flags.Bool("regional", false, "split local web game workers between US and Europe")
	return func() (*server.Server, error) {
		return localGame(ctx, module, *nodes, *video, FromEnv(), socket.FromEnv(), *regional)
	}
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
	return localGame(ctx, module, n, video, cfg, web, false)
}

func localGame(ctx context.Context, module sessionengine.Module, n int, video bool, cfg Config, web socket.Config, regional bool) (*server.Server, error) {
	var dir string
	server.MustBindEnv(config.Fields{"web_dir": config.String(&dir)})
	if regional && (dir == "" || n < 2) {
		return nil, errors.New("regional mode needs WEB_DIR and at least two engines")
	}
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
	if err := cfg.readRecording(); err != nil {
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
		if i == 0 {
			runner.open = func(ctx context.Context) error {
				if err := cfg.openRecording(ctx, s, pool); err != nil || !video {
					return err
				}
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
	s.Handle("GET /ping", authority.GraphQL())
	s.Handle("POST /graphql", authority.GraphQL())
	serve := func(ctx context.Context, conn ports.Stream, key, ticket string) {
		if v, ok := pending.LoadAndDelete(key); ok {
			record := v.(*admission)
			pool.Serve(ctx, record.receiver, conn, ticket, record.message)
		}
	}
	type shard struct {
		region, path string
		workers      []inspector.Target
	}
	shards := []shard{{"local", "/", targets}}
	if dir != "" {
		shards[0].path = "/us/"
		s.Handle("GET /", http.FileServer(http.Dir(dir)))
	}
	if regional {
		// Keep separate placement and room state behind the shared Notary.
		shards = []shard{{"us", "/us/", targets[:n/2]}, {"eu", "/eu/", targets[n/2:]}}
		s.Handle("GET /regions", authority.LocalRegions())
	} else {
		s.Handle("GET /regions", authority.LocalDirectory(shards[0].path))
	}
	for _, shard := range shards {
		lobby, err := inspector.NewLobby(s.Context, module.Describe(), shard.region, video, 12, shard.workers)
		if err != nil {
			s.Close()
			return nil, err
		}
		s.Manage(lobby.Service())
		web.Region = shard.region
		edge, err := socket.Local(s.Context, web, lobby, authority, serve)
		if err != nil {
			s.Close()
			return nil, err
		}
		s.Manage(edge)
		if shard.path == "/" {
			s.Handle("/", edge)
		} else {
			s.Handle("GET "+shard.path, http.StripPrefix(shard.path[:len(shard.path)-1], edge))
		}
	}
	return s.Ready()
}
