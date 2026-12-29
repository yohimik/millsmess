package queue

import (
	"context"
	"errors"
	"os"
	"strconv"
	"strings"

	"github.com/yohimik/millsmess/pkg/adapters/gcpubsub"
	"github.com/yohimik/millsmess/pkg/adapters/kafka"
	"github.com/yohimik/millsmess/pkg/ports"
)

func Topic(region string) string { return "mme." + region + ".engine.node-1" }

type Config struct {
	Node                              int
	Kafka, Driver, Project, Namespace string
}

func (cfg Config) Topic(region string) string {
	name := "mme." + region + ".engine.node-" + strconv.Itoa(max(1, cfg.Node))
	if cfg.Namespace != "" {
		return cfg.Namespace + "." + name
	}
	return name
}

func (cfg Config) Group(region string) string {
	game := cfg.Namespace
	if game == "" {
		game = "stare"
	}
	group := game + "-" + region
	if cfg.Node > 1 {
		group += "-" + strconv.Itoa(cfg.Node)
	}
	return group
}

func FromEnv() Config {
	return Config{Namespace: os.Getenv("MILLSMESS_NAMESPACE"), Kafka: os.Getenv("KAFKA_ADDR"), Driver: os.Getenv("QUEUE_DRIVER"), Project: os.Getenv("GOOGLE_CLOUD_PROJECT")}
}

// OpenPublisher opens the outbound transport without provisioning an inbox.
func (cfg Config) OpenPublisher(ctx context.Context, topic string) (ports.Queue, error) {
	if cfg.Driver == "pubsub" {
		return gcpubsub.Open(ctx, cfg.Project, "", topic)
	}
	return cfg.Open(ctx, "")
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
		return gcpubsub.Open(ctx, project, "", cfg.Topic("us"), cfg.Topic("eu"))
	default:
		return nil, errors.New("QUEUE_DRIVER must be kafka or pubsub")
	}
}
