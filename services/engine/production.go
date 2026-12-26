//go:build !mme_dev

package engine

import (
	"context"
	"flag"

	"github.com/yohimik/millsmess/internal/server"
	"github.com/yohimik/millsmess/pkg/sessionengine"
)

func configure(_ *flag.FlagSet, ctx context.Context, module sessionengine.Module) func() (*server.Server, error) {
	return func() (*server.Server, error) { return NewServer(ctx, module, FromEnv()) }
}
