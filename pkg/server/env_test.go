package server

import (
	"os"
	"testing"

	"github.com/yohimik/kit/pkg/config"
)

func TestBindEnv(t *testing.T) {
	var value string
	limit := 7
	fields := config.Fields{
		"test_bind_value": config.String(&value),
		"test_bind_limit": PositiveLimit(&limit),
	}
	t.Setenv("TEST_BIND_LIMIT", "")
	if err := os.Unsetenv("TEST_BIND_LIMIT"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TEST_BIND_VALUE", " a=b ")
	t.Setenv("TEST_BIND_UNRELATED", "ignored")
	MustBindEnv(fields)
	if value != " a=b " || limit != 7 {
		t.Fatal(value, limit)
	}
	t.Setenv("TEST_BIND_VALUE", "")
	for raw, want := range map[string]int{"": -1, "0": -1, "-1": -1, "0x10": -1, "1_0": -1, "08": 8, "+12": 12} {
		t.Setenv("TEST_BIND_LIMIT", raw)
		MustBindEnv(fields)
		if value != "" || limit != want {
			t.Fatalf("value %q, limit %q decoded as %d, want %d", value, raw, limit, want)
		}
	}
}

func TestBindEnvRejectsInvalidDeclarations(t *testing.T) {
	t.Setenv("TEST_BIND_VALUE", "value")
	var value string
	for name, fields := range map[string]config.Fields{
		"duplicate": {"test-bind-value": config.String(&value), "test_bind_value": config.String(&value)},
		"unfolded":  {"TEST_BIND_VALUE": config.String(&value)},
	} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Fatal("invalid binding accepted")
				}
			}()
			MustBindEnv(fields)
		})
	}
}
