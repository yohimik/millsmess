package queue

import (
	"context"
	"errors"
	"os"
	"strings"

	"github.com/yohimik/millsmess/pkg/adapters/gcpubsub"
	"github.com/yohimik/millsmess/pkg/adapters/kafka"
	"github.com/yohimik/millsmess/pkg/ports"
)

func Topic(region string) string { return "mme." + region + ".engine.node-1" }

type Config struct {
	Kafka, Driver, Project string
}

func FromEnv() Config {
	return Config{Kafka: os.Getenv("KAFKA_ADDR"), Driver: os.Getenv("QUEUE_DRIVER"), Project: os.Getenv("GOOGLE_CLOUD_PROJECT")}
}

func (cfg Config) Open(ctx context.Context, inbox string) (ports.Queue, error) {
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
