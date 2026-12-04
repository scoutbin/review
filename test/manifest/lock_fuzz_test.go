package manifest_test

import (
	"testing"

	"github.com/scoutbin/review/internal/change"
	"github.com/scoutbin/review/internal/manifest"
)

var lockSeeds = map[string][]string{
	"go.sum":            {"a v1.0.0 h1:A=\na v1.0.0/go.mod h1:B=\n"},
	"package-lock.json": {`{"lockfileVersion":3,"packages":{"":{},"node_modules/a":{"version":"1.0.0","resolved":"https://u:p@registry.npmjs.org/a/-/a-1.0.0.tgz?x=1","integrity":"sha512-A"}}}`, `{"lockfileVersion":1,"dependencies":{"a":{"version":"1","dependencies":{"b":{"version":"2"}}}}}`},
	"pnpm-lock.yaml":    {"lockfileVersion: '9.0'\n\npackages:\n\n  a@1.0.0(b@2.0.0):\n    resolution: {integrity: sha512-A, tarball: https://x.example/a.tgz}\n", "lockfileVersion: 5.4\npackages:\n  /a/1.0.0_b@2.0.0:\n    resolution: {integrity: sha512-A}\n"},
	"yarn.lock":         {"# yarn lockfile v1\n\n\"a@^1\", a@^1.0:\n  version \"1.0.0\"\n  resolved \"https://registry.yarnpkg.com/a/-/a-1.0.0.tgz#abc\"\n  integrity sha512-A\n", "__metadata:\n  version: 6\n\n\"a@npm:^1\":\n  version: 1.0.0\n  resolution: \"a@npm:1.0.0\"\n  checksum: abc\n"},
	"Cargo.lock":        {"version = 3\n\n[[package]]\nname = \"a\"\nversion = \"1.0.0\"\nsource = \"registry+https://github.com/rust-lang/crates.io-index\"\nchecksum = \"abc\"\n"},
	"poetry.lock":       {"[[package]]\nname = \"a\"\nversion = \"1.0.0\"\n\n[package.source]\ntype = \"git\"\nurl = \"https://x.example/a.git\"\n"},
	"uv.lock":           {"version = 1\n\n[[package]]\nname = \"a\"\nversion = \"1.0.0\"\nsource = { registry = \"https://pypi.org/simple\" }\n"},
}

// FuzzDiffLock checks that no input, in any lockfile format, panics or breaks
// the bound on the entries it returns.
func FuzzDiffLock(f *testing.F) {
	names := []string{"go.sum", "package-lock.json", "pnpm-lock.yaml", "yarn.lock", "Cargo.lock", "poetry.lock", "uv.lock"}
	for i, name := range names {
		for _, seed := range lockSeeds[name] {
			f.Add(byte(i), []byte(seed), []byte(seed+"\n"))
		}
	}
	f.Fuzz(func(t *testing.T, format byte, base, head []byte) {
		deps, err := manifest.DiffLock(names[int(format)%len(names)], base, head)
		if err == nil && len(deps) > 2*change.MaxLockEntries {
			t.Fatalf("%d changes", len(deps))
		}
	})
}
