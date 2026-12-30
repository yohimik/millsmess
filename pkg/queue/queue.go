package queue

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/yohimik/kit/pkg/config"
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
	binding := config.EnvBinding{OverrideSettings: config.EnvBindingSettings{
		Keys: []string{"MILLSMESS_NAMESPACE", "KAFKA_ADDR", "QUEUE_DRIVER", "GOOGLE_CLOUD_PROJECT"},
	}}
	values, err := binding.Overrides(context.Background())
	if err != nil {
		panic(err) // Only duplicate names in the fixed key list can fail.
	}
	return Config{
		Namespace: config.WeakScalarString(values["MILLSMESS_NAMESPACE"]),
		Kafka:     config.WeakScalarString(values["KAFKA_ADDR"]),
		Driver:    config.WeakScalarString(values["QUEUE_DRIVER"]),
		Project:   config.WeakScalarString(values["GOOGLE_CLOUD_PROJECT"]),
	}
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
