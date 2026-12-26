package backends

import (
	"context"
	"errors"
	"os"
	"strings"

	"github.com/staringfun/millsmess/internal/server"
	"github.com/staringfun/millsmess/pkg/adapters/gcpubsub"
	"github.com/staringfun/millsmess/pkg/adapters/kafka"
	"github.com/staringfun/millsmess/pkg/adapters/redisstore"
	"github.com/staringfun/millsmess/pkg/ports"
)

func Topic(region string) string { return "mme." + region + ".engine.node-1" }

type Config struct {
	Redis, Kafka, Driver, Project string
}

func FromEnv() Config {
	return Config{Redis: os.Getenv("REDIS_ADDR"), Kafka: os.Getenv("KAFKA_ADDR"), Driver: os.Getenv("QUEUE_DRIVER"), Project: os.Getenv("GOOGLE_CLOUD_PROJECT")}
}

type Backends struct {
	Store ports.Handoff
	Queue ports.Queue
}

func (cfg Config) Open(s *server.Server, inbox string) (Backends, error) {
	addr := cfg.Redis
	if addr == "" {
		return Backends{}, errors.New("REDIS_ADDR required")
	}
	q, err := cfg.openQueue(s.Context, inbox)
	if err != nil {
		return Backends{}, err
	}
	store := redisstore.Open(addr)
	s.OnClose(store.Close)
	s.OnClose(q.Close)
	return Backends{store, q}, nil
}

func (b Backends) Ready(ctx context.Context) bool {
	return b.Store.Ping(ctx) == nil && b.Queue.Ping(ctx) == nil
}

func (cfg Config) openQueue(ctx context.Context, inbox string) (ports.Queue, error) {
	switch cfg.Driver {
	case "", "kafka":
		addr := cfg.Kafka
		if addr == "" {
			return nil, errors.New("KAFKA_ADDR required")
		}
		return kafka.Open(strings.Split(addr, ","), inbox)
	case "pubsub":
		project := cfg.Project
		if inbox != "" {
			return gcpubsub.Open(ctx, project, inbox)
		}
		return gcpubsub.Open(ctx, project, "", Topic("us"), Topic("eu"))
	default:
		return nil, errors.New("QUEUE_DRIVER must be kafka or pubsub")
	}
}
