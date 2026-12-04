// Package cache holds the directory for the compiled grammars, which keeps
// every call from compiling them again. The compiled code is loaded and run as
// it is, so the directory must be private to the current user.
package cache

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"runtime/debug"
)

// ErrInsecure is returned by Ensure for a directory that others may write to.
var ErrInsecure = errors.New("directory is not private to the current user")

// Dir is the directory of the compiled grammars of this build of review, below
// the cache directory of the current user. It is empty when that has no
// location.
func Dir() string {
	base, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	sum := sha256.Sum256([]byte(build()))
	return filepath.Join(base, "review", "code", hex.EncodeToString(sum[:8]))
}

// Ensure creates dir and its parents below the user cache directory when
// needed, and checks that dir and the directory above it are private to the
// current user.
func Ensure(dir string) error {
	for _, d := range []string{filepath.Dir(dir), dir} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return err
		}
		info, err := os.Lstat(d)
		if err != nil {
			return err
		}
		if !info.IsDir() || insecure(info) {
			return ErrInsecure
		}
	}
	return nil
}

// build identifies this build, whose grammars the compiled code belongs to.
func build() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return ""
	}
	id := info.Main.Version
	for _, dep := range info.Deps {
		if dep.Path == "github.com/scoutbin/syntax" || dep.Path == "github.com/tetratelabs/wazero" {
			id += " " + dep.Path + "@" + dep.Version
		}
	}
	return id
}
