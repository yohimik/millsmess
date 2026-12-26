package inspector

import (
	"os"
	"path/filepath"
	"testing"
)

func TestConfiguration(t *testing.T) {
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
	t.Setenv("REDIS_ADDR", "unused")
	t.Setenv("GOOGLE_CLOUD_PROJECT", "")
	t.Setenv("KAFKA_ADDR", "")
	for _, bad := range []string{"typo", "pubsub", "kafka"} {
		t.Setenv("QUEUE_DRIVER", bad)
		if run(t.Context(), args) == nil {
			t.Fatal(bad)
		}
	}
}
