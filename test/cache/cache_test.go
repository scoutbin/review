package cache_test

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/scoutbin/review/internal/cache"
)

func TestEnsure(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("permission bits do not apply")
	}
	testcases := []struct {
		name  string
		setup func(t *testing.T, parent string)
		err   error
	}{
		{"creates a private directory", func(*testing.T, string) {}, nil},
		{"accepts an existing private directory", func(t *testing.T, p string) {
			if err := os.MkdirAll(filepath.Join(p, "code", "x"), 0o700); err != nil {
				t.Fatal(err)
			}
		}, nil},
		{"rejects a directory others can write", func(t *testing.T, p string) {
			if err := os.MkdirAll(filepath.Join(p, "code", "x"), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(filepath.Join(p, "code", "x"), 0o777); err != nil {
				t.Fatal(err)
			}
		}, cache.ErrInsecure},
		{"rejects an insecure parent", func(t *testing.T, p string) {
			if err := os.MkdirAll(filepath.Join(p, "code"), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(filepath.Join(p, "code"), 0o770); err != nil {
				t.Fatal(err)
			}
		}, cache.ErrInsecure},
		{"rejects a symlink", func(t *testing.T, p string) {
			if err := os.MkdirAll(filepath.Join(p, "code"), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(t.TempDir(), filepath.Join(p, "code", "x")); err != nil {
				t.Fatal(err)
			}
		}, cache.ErrInsecure},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			parent := filepath.Join(t.TempDir(), "review")
			if err := os.Mkdir(parent, 0o700); err != nil {
				t.Fatal(err)
			}
			tc.setup(t, parent)
			dir := filepath.Join(parent, "code", "x")
			if err := cache.Ensure(dir); err != tc.err {
				t.Fatalf("Ensure = %v, want %v", err, tc.err)
			}
			if tc.err == nil {
				if info, err := os.Stat(dir); err != nil || info.Mode().Perm() != 0o700 {
					t.Errorf("directory %v, %v", info, err)
				}
			}
		})
	}
}
