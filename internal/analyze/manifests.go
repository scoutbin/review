package analyze

import (
	"bytes"
	"errors"
	"slices"

	"github.com/scoutbin/review/internal/change"
	"github.com/scoutbin/review/internal/git"
	"github.com/scoutbin/review/internal/manifest"
	"github.com/scoutbin/review/internal/patch"
)

// readManifests sets the dependency changes of the sensitive manifests of c,
// vendored ones excepted. A manifest that cannot be read or parsed is marked
// so and never fails the run, and the manifests after the first
// change.MaxManifests are not read. An error is a failure of git.
func readManifests(src *git.Sources, c change.Change) ([]change.SensitiveFile, error) {
	vendored := map[string]bool{}
	for _, f := range c.SkippedFiles {
		vendored[f.Path] = vendored[f.Path] || f.Reason == change.Vendored
	}
	out := slices.Clone(c.Sensitive)
	read := 0
	for i, s := range out {
		if !manifest.Supported(s.Path) || !slices.Contains(s.Kinds, change.Dependency) || vendored[s.Path] {
			continue
		}
		read++
		if read > change.MaxManifests || slices.ContainsFunc(s.Kinds, func(k change.Kind) bool { return k == change.Symlink || k == change.Submodule }) {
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

func manifestChanges(src *git.Sources, s change.SensitiveFile) ([]change.DependencyChange, bool, error) {
	f := patch.File{Path: s.Path, OldPath: s.OldPath, Status: s.Status, OldOID: s.OldOID, NewOID: s.NewOID}
	var sides [2][]byte
	for i, read := range []func(patch.File) ([]byte, error){src.Base, src.Head} {
		data, err := read(f)
		switch {
		case errors.Is(err, git.ErrAbsent):
		case errors.Is(err, git.ErrUnusable):
			return nil, false, nil
		case err != nil:
			return nil, false, err
		default:
			sides[i] = data
		}
	}
	deps, ok := manifest.Diff(s.Path, trimBOM(sides[0]), trimBOM(sides[1]))
	return deps, ok, nil
}

// trimBOM drops a byte order mark and keeps a nil side nil.
func trimBOM(data []byte) []byte {
	if data == nil {
		return nil
	}
	return bytes.TrimPrefix(data, bom)
}
