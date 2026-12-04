package analyze

import (
	"bytes"
	"errors"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/scoutbin/review/internal/change"
	"github.com/scoutbin/review/internal/git"
	"github.com/scoutbin/review/internal/manifest"
	"github.com/scoutbin/review/internal/patch"
)

// readManifests sets the dependency changes of the sensitive manifests and
// lockfiles of c, vendored ones excepted. A file that cannot be read or parsed
// is marked so and never fails the run, and the manifests after the first
// change.MaxManifests and the lockfiles after the first change.MaxLockfiles
// are not read. An error is a failure of git.
func readManifests(src *git.Sources, c change.Change) ([]change.SensitiveFile, error) {
	vendored := vendoredPaths(c)
	out := slices.Clone(c.Sensitive)
	var manifests, locks int
	for i, s := range out {
		if !slices.Contains(s.Kinds, change.Dependency) || vendored[s.Path] {
			continue
		}
		special := slices.ContainsFunc(s.Kinds, func(k change.Kind) bool { return k == change.Symlink || k == change.Submodule })
		if lock, ok := manifest.LockOf(s.Path); ok {
			out[i].Lockfile = true
			out[i].LockfileOnly = s.Status != patch.ModeOnly && !manifestChanged(c.Sensitive, s.Path, lock)
			if lock.MaxSize == 0 {
				continue
			}
			if locks++; locks > change.MaxLockfiles || special {
				out[i].Manifest, out[i].Reason = change.ManifestNotParsed, "after the first "+strconv.Itoa(change.MaxLockfiles)+" lockfiles"
				if special {
					out[i].Reason = "symlink or submodule"
				}
				continue
			}
			var err error
			if out[i].Dependencies, out[i].Reason, err = lockChanges(src, s, lock.MaxSize); err != nil {
				return nil, err
			}
			out[i].Manifest = change.ManifestParsed
			if out[i].Reason != "" {
				out[i].Manifest = change.ManifestNotParsed
			}
			continue
		}
		if !manifest.Supported(s.Path) {
			continue
		}
		if manifests++; manifests > change.MaxManifests || special {
			out[i].Manifest = change.ManifestNotParsed
			continue
		}
		deps, ok, err := manifestChanges(src, s)
		if err != nil {
			return nil, err
		}
		out[i].Manifest, out[i].Dependencies = change.ManifestNotParsed, nil
		if ok {
			out[i].Manifest, out[i].Dependencies = change.ManifestParsed, deps
		}
	}
	return out, nil
}

func vendoredPaths(c change.Change) map[string]bool {
	vendored := map[string]bool{}
	for _, f := range c.SkippedFiles {
		vendored[f.Path] = vendored[f.Path] || f.Reason == change.Vendored
	}
	return vendored
}

// manifestChanged is whether a manifest that the lockfile at p resolves
// changed in c: one of the same directory, or below it for a workspace. A mode
// change alone is no change.
func manifestChanged(files []change.SensitiveFile, p string, lock manifest.Lock) bool {
	dir := path.Dir(strings.ToLower(p))
	return slices.ContainsFunc(files, func(f change.SensitiveFile) bool {
		if f.Status == patch.ModeOnly {
			return false
		}
		for _, q := range []string{f.Path, f.OldPath} {
			q = strings.ToLower(q)
			if path.Base(q) != lock.Manifest {
				continue
			}
			d := path.Dir(q)
			if d == dir || lock.Nested && (dir == "." || strings.HasPrefix(d, dir+"/")) {
				return true
			}
		}
		return false
	})
}

// readSides reads the base and the head side of a file, up to limit bytes
// each. A side that does not exist is nil.
func readSides(src *git.Sources, s change.SensitiveFile, limit int64) ([2][]byte, error) {
	f := patch.File{Path: s.Path, OldPath: s.OldPath, Status: s.Status, OldOID: s.OldOID, NewOID: s.NewOID}
	var sides [2][]byte
	for i, read := range []func(patch.File, int64) ([]byte, error){src.BaseUpTo, src.HeadUpTo} {
		data, err := read(f, limit)
		switch {
		case errors.Is(err, git.ErrAbsent):
		case err != nil:
			return sides, err
		default:
			sides[i] = bytes.TrimPrefix(data, bom)
		}
	}
	return sides, nil
}

func manifestChanges(src *git.Sources, s change.SensitiveFile) ([]change.DependencyChange, bool, error) {
	sides, err := readSides(src, s, change.MaxSize)
	switch {
	case errors.Is(err, git.ErrUnusable):
		return nil, false, nil
	case err != nil:
		return nil, false, err
	}
	deps, ok := manifest.Diff(s.Path, sides[0], sides[1])
	return deps, ok, nil
}

// lockChanges reads the package changes of a lockfile. A lockfile that cannot
// be read or parsed gives a reason and no changes. An error is a failure of
// git.
func lockChanges(src *git.Sources, s change.SensitiveFile, limit int64) ([]change.DependencyChange, string, error) {
	sides, err := readSides(src, s, limit)
	switch {
	case errors.Is(err, git.ErrTooLarge):
		return nil, "over " + strconv.FormatInt(limit>>20, 10) + " MiB", nil
	case errors.Is(err, git.ErrUnusable):
		return nil, "unreadable", nil
	case err != nil:
		return nil, "", err
	}
	deps, err := manifest.DiffLock(s.Path, sides[0], sides[1])
	if err != nil {
		return nil, err.Error(), nil
	}
	return deps, "", nil
}
