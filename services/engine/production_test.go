//go:build !mme_dev

package engine

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestProductionFileBindings(t *testing.T) {
	dir := t.TempDir()
	fleet := filepath.Join(dir, "fleet.json")
	password := filepath.Join(dir, "redis-password")
	t.Setenv("MILLSMESS_FLEET_FILE", fleet)
	t.Setenv("REDIS_PASSWORD_FILE", password)
	t.Setenv("ENGINE_ZONE", "us-central1-a")
	start := configure(nil, t.Context(), testGame())
	expectMissing := func(want string) {
		t.Helper()
		_, err := start()
		var missing *os.PathError
		if !errors.As(err, &missing) || missing.Path != want || !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("expected missing %s, got %v", want, err)
		}
	}
	expectMissing(fleet)
	check(t, os.WriteFile(fleet, []byte(`{"node":1,"count":1,"cores":1,"publicIP":"192.0.2.1"}`), 0600))
	expectMissing(password)
}
