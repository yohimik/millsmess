package engine

import (
	"context"
	"errors"
	"os"

	"github.com/yohimik/millsmess/pkg/adapters/redisstore"
	"github.com/yohimik/millsmess/pkg/ports"
	"github.com/yohimik/millsmess/pkg/queue"
	"github.com/yohimik/millsmess/pkg/server"
)

type BackendConfig struct {
	QueueConfig   queue.Config
	Redis         string
	RedisPassword string
	// Repositories supplied by the caller remain caller-owned.
	Repositories ports.EngineRepositories
}

func backendsFromEnv() BackendConfig {
	return BackendConfig{QueueConfig: queue.FromEnv(), Redis: os.Getenv("REDIS_ADDR")}
}

type Backends struct {
	Repositories ports.EngineRepositories
	Queue        ports.Queue
}

func (cfg BackendConfig) Open(s *server.Server, inbox string) (Backends, error) {
	addr := cfg.Redis
	if cfg.Repositories == nil && addr == "" {
		return Backends{}, errors.New("REDIS_ADDR required")
	}
	q, err := cfg.QueueConfig.Open(s.Context, inbox)
	if err != nil {
		return Backends{}, err
	}
	s.OnClose(q.Close)
	if cfg.Repositories == nil {
		repositories := redisstore.OpenAuthenticated(addr, cfg.RedisPassword)
		s.OnClose(repositories.Close)
		cfg.Repositories = repositories
	}
	return Backends{cfg.Repositories, q}, nil
}

func (b Backends) Ready(ctx context.Context) bool {
	return b.Repositories.Ping(ctx) == nil && b.Queue.Ping(ctx) == nil
}
