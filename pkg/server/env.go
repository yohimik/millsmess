package server

import (
	"context"
	"strconv"

	"github.com/yohimik/kit/pkg/config"
)

// MustBindEnv applies only present variables, leaving defaults intact. Callers
// declare static, lowercase keys and setters that accept every string. A binding
// error indicates a programming mistake. Services validate values after options.
func MustBindEnv(fields config.Fields) {
	binding := config.EnvBinding{OverrideSettings: config.EnvBindingSettings{Keys: config.SortedKeys(fields)}}
	values, err := binding.Overrides(context.Background())
	if err != nil {
		panic(err)
	}
	if err := config.DecodeObject(map[string]any(values), "", fields); err != nil {
		panic(err)
	}
}

// PositiveLimit preserves decimal syntax (including leading zeros). An explicit
// invalid limit must fail validation even when zero means "use the default".
func PositiveLimit(dst *int) config.Setter {
	return func(value any, _ string) error {
		n, err := strconv.Atoi(config.WeakScalarString(value))
		if err != nil || n < 1 {
			n = -1
		}
		*dst = n
		return nil
	}
}
