//go:build !mme_dev

package engine

import (
	"context"
	"flag"
	"os"
	"strings"

	"github.com/yohimik/kit/pkg/config"
	"github.com/yohimik/millsmess/pkg/server"
	"github.com/yohimik/millsmess/pkg/sessionengine"
)

func configure(_ *flag.FlagSet, ctx context.Context, module sessionengine.Module) func() (*server.Server, error) {
	return func() (*server.Server, error) {
		cfg := FromEnv()
		var fleetFile, passwordFile string
		server.MustBindEnv(config.Fields{
			"millsmess_fleet_file": config.String(&fleetFile),
			"redis_password_file":  config.String(&passwordFile),
		})
		if fleetFile != "" {
			if err := cfg.loadFleet(fleetFile); err != nil {
				return nil, err
			}
		}
		if passwordFile != "" {
			raw, err := os.ReadFile(passwordFile)
			if err != nil {
				return nil, err
			}
			cfg.Backends.RedisPassword = strings.TrimSpace(string(raw))
		}
		return NewServer(ctx, module, cfg)
	}
}
