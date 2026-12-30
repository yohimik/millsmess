package inspector

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestConfiguration(t *testing.T) {
	t.Setenv("MILLSMESS_PROFILE", "")
	file := filepath.Join(t.TempDir(), "profile.json")
	args := []string{"-profile", file}
	if run(t.Context(), args) == nil {
		t.Fatal("missing profile")
	}
	for _, raw := range []string{"{", "{}"} {
		check(t, os.WriteFile(file, []byte(raw), 0644))
		if run(t.Context(), args) == nil {
			t.Fatal(raw)
		}
	}
	check(t, os.WriteFile(file, []byte(`{"gameId":"test","gameBuild":"build","tickRate":30,"maxPlayers":1,"schemaHash":"0123456789abcdef0123456789abcdef"}`), 0644))
	t.Setenv("REGION", "us")
	t.Setenv("MILLSMESS_PROFILE", "{")
	var syntax *json.SyntaxError
	if err := run(t.Context(), args); !errors.As(err, &syntax) {
		t.Fatalf("inline profile should take precedence over the file, got %v", err)
	}
	t.Setenv("MILLSMESS_PROFILE", "")
	t.Setenv("GOOGLE_CLOUD_PROJECT", "")
	t.Setenv("KAFKA_ADDR", "")
	for _, bad := range []string{"typo", "pubsub", "kafka"} {
		t.Setenv("QUEUE_DRIVER", bad)
		if run(t.Context(), args) == nil {
			t.Fatal(bad)
		}
	}
}
