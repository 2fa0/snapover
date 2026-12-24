package identity

import (
	"os"
	"runtime"
	"testing"
)

func TestLoadOrCreateStable(t *testing.T) {
	dir := t.TempDir()
	a, err := LoadOrCreate(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(a.DeviceID) != 32 || len(a.Fingerprint) != 64 {
		t.Fatalf("id %q fp %q", a.DeviceID, a.Fingerprint)
	}
	info, err := os.Stat(dir + "/identity/key.pem")
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("key mode %o", info.Mode().Perm())
	}
	b, err := LoadOrCreate(dir)
	if err != nil {
		t.Fatal(err)
	}
	if a.DeviceID != b.DeviceID || a.Fingerprint != b.Fingerprint {
		t.Fatalf("identity changed: %s -> %s", a, b)
	}
}

func TestLoadOrCreateHealsBrokenIdentity(t *testing.T) {
	for _, tc := range []struct {
		name    string
		breakFn func(t *testing.T, dir string)
	}{
		{
			name: "missing-key",
			breakFn: func(t *testing.T, dir string) {
				if err := os.Remove(dir + "/identity/key.pem"); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "corrupt-key",
			breakFn: func(t *testing.T, dir string) {
				if err := os.WriteFile(dir+"/identity/key.pem", []byte("not-a-key"), 0o600); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "mismatched-pair",
			breakFn: func(t *testing.T, dir string) {
				other := t.TempDir()
				if _, err := LoadOrCreate(other); err != nil {
					t.Fatal(err)
				}
				otherKey, err := os.ReadFile(other + "/identity/key.pem")
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(dir+"/identity/key.pem", otherKey, 0o600); err != nil {
					t.Fatal(err)
				}
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			first, err := LoadOrCreate(dir)
			if err != nil {
				t.Fatal(err)
			}
			tc.breakFn(t, dir)
			healed, err := LoadOrCreate(dir)
			if err != nil {
				t.Fatalf("LoadOrCreate did not heal %s: %v", tc.name, err)
			}
			if healed.DeviceID == first.DeviceID {
				t.Fatalf("expected regenerated identity for %s", tc.name)
			}
			again, err := LoadOrCreate(dir)
			if err != nil {
				t.Fatal(err)
			}
			if again.DeviceID != healed.DeviceID || again.Fingerprint != healed.Fingerprint {
				t.Fatalf("healed identity not stable: %s -> %s", healed, again)
			}
		})
	}
}

func TestLoadOrCreateTightensPermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX permission bits are not enforced on Windows")
	}
	dir := t.TempDir()
	first, err := LoadOrCreate(dir)
	if err != nil {
		t.Fatal(err)
	}
	idDir := dir + "/identity"
	keyPath := idDir + "/key.pem"
	if err := os.Chmod(idDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(keyPath, 0o644); err != nil {
		t.Fatal(err)
	}
	second, err := LoadOrCreate(dir)
	if err != nil {
		t.Fatal(err)
	}
	if second.DeviceID != first.DeviceID {
		t.Fatalf("identity changed: %s -> %s", first.DeviceID, second.DeviceID)
	}
	dirInfo, err := os.Stat(idDir)
	if err != nil {
		t.Fatal(err)
	}
	if dirInfo.Mode().Perm() != 0o700 {
		t.Fatalf("dir mode = %o, want 0700", dirInfo.Mode().Perm())
	}
	keyInfo, err := os.Stat(keyPath)
	if err != nil {
		t.Fatal(err)
	}
	if keyInfo.Mode().Perm() != 0o600 {
		t.Fatalf("key mode = %o, want 0600", keyInfo.Mode().Perm())
	}
}
