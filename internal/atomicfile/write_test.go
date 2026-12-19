package atomicfile

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestDirectorySyncFailureIsAfterCommit(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state")
	for _, value := range []string{"paired", "updated", "empty"} {
		called := false
		err := write(path, []byte(value), 0600, func(parent string) error {
			called = true
			data, err := os.ReadFile(path)
			if err != nil || string(data) != value || parent != dir {
				t.Fatalf("before sync: %q %v", data, err)
			}
			return errors.New("sync failed")
		})
		if err != nil || !called {
			t.Fatalf("caller would roll back a committed change: %v", err)
		}
	}
}
