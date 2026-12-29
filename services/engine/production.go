//go:build !mme_dev

package engine

import (
	"context"
	"flag"
	"os"
	"strings"

	"github.com/yohimik/millsmess/pkg/server"
	"github.com/yohimik/millsmess/pkg/sessionengine"
)

func configure(_ *flag.FlagSet, ctx context.Context, module sessionengine.Module) func() (*server.Server, error) {
	return func() (*server.Server, error) {
		cfg := FromEnv()
		if path := os.Getenv("MILLSMESS_FLEET_FILE"); path != "" {
			if err := cfg.loadFleet(path); err != nil {
				return nil, err
			}
		}
		if path := os.Getenv("REDIS_PASSWORD_FILE"); path != "" {
			raw, err := os.ReadFile(path)
			if err != nil {
				return nil, err
			}
			cfg.Backends.RedisPassword = strings.TrimSpace(string(raw))
		}
		return NewServer(ctx, module, cfg)
	}
}
