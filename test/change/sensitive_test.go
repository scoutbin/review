package change_test

import (
	"fmt"
	"slices"
	"testing"

	"github.com/scoutbin/review/internal/change"
	"github.com/scoutbin/review/internal/patch"
)

func TestSensitiveKinds(t *testing.T) {
	dep, ci, build, gov := []change.Kind{change.Dependency}, []change.Kind{change.CI}, []change.Kind{change.Build}, []change.Kind{change.Governance}
	testcases := []struct {
		name string
		file patch.File
		want []change.Kind
	}{
		{"go manifest", file("go.mod", patch.Modified, added("x")), dep},
		{"requirements variant", file("requirements-dev.txt", patch.Modified, added("x")), dep},
		{"project file by glob", file("src/App/App.csproj", patch.Modified, added("x")), dep},
		{"nested manifest", file("packages/web/package.json", patch.Modified, added("x")), dep},
		{"manifest under vendor", file("vendor/github.com/x/y/go.mod", patch.Modified, added("x")), dep},
		{"upper case name", file("CARGO.TOML", patch.Modified, added("x")), dep},
		{"lockfile mode change", patch.File{Path: "Cargo.lock", Status: patch.ModeOnly, OldMode: "100644", NewMode: "100755"}, []change.Kind{change.Dependency, change.Mode}},
		{"workflow", file(".github/workflows/ci.yml", patch.Modified, added("x")), ci},
		{"nested path of a workflow directory", file(".github/workflows/sub/deploy.yml", patch.Added, added("x")), ci},
		{"local action", file(".github/actions/setup/run.sh", patch.Modified, added("x")), ci},
		{"action definition at depth", file("tools/lint/action.yaml", patch.Modified, added("x")), ci},
		{"circleci", file(".circleci/config.yml", patch.Modified, added("x")), ci},
		{"workflow directory below the root", file("docs/.github/workflows/ci.yml", patch.Modified, added("x")), nil},
		{"dockerfile variant", file("deploy/Dockerfile.prod", patch.Modified, added("x")), build},
		{"makefile", file("makefile", patch.Modified, added("x")), build},
		{"cargo config at depth", file("crates/a/.cargo/config.toml", patch.Modified, added("x")), build},
		{"root install script", file("install.sh", patch.Modified, added("x")), build},
		{"install script below the root", file("scripts/install.sh", patch.Modified, added("x")), nil},
		{"root setup script", file("setup.py", patch.Modified, added("x")), build},
		{"codeowners in github", file(".github/CODEOWNERS", patch.Modified, added("x")), gov},
		{"codeowners elsewhere", file("src/CODEOWNERS", patch.Modified, added("x")), nil},
		{"agent instructions at depth", file("pkg/a/AGENTS.md", patch.Modified, added("x")), gov},
		{"claude directory", file(".claude/settings.json", patch.Modified, added("x")), gov},
		{"license at the root", file("LICENSE-APACHE", patch.Modified, added("x")), gov},
		{"license of a vendored module", file("vendor/x/LICENSE", patch.Modified, added("x")), nil},
		{"near miss of a manifest", file("go.mod.bak", patch.Modified, added("x")), nil},
		{"near miss of a name", file("docs/my-makefile.md", patch.Modified, added("x")), nil},
		{"plain code", file("main.go", patch.Modified, added("x")), nil},
		{"two path kinds sort in table order", file(".github/workflows/Dockerfile", patch.Modified, added("x")), []change.Kind{change.CI, change.Build}},
		{"made executable", patch.File{Path: "run.sh", Status: patch.ModeOnly, OldMode: "100644", NewMode: "100755"}, []change.Kind{change.Mode}},
		{"executable made regular", patch.File{Path: "run.sh", Status: patch.ModeOnly, OldMode: "100755", NewMode: "100644"}, []change.Kind{change.Mode}},
		{"added executable", patch.File{Path: "run.sh", Status: patch.Added, NewMode: "100755"}, []change.Kind{change.Mode}},
		{"added regular file", patch.File{Path: "run.sh", Status: patch.Added, NewMode: "100644"}, nil},
		{"deleted executable", patch.File{Path: "run.sh", Status: patch.Deleted, OldMode: "100755"}, nil},
		{"unchanged mode", patch.File{Path: "run.sh", Status: patch.Modified, OldMode: "100755", NewMode: "100755"}, nil},
		{"symlink added", patch.File{Path: "l", Status: patch.Added, NewMode: "120000"}, []change.Kind{change.Symlink}},
		{"symlink removed", patch.File{Path: "l", Status: patch.Deleted, OldMode: "120000"}, []change.Kind{change.Symlink}},
		{"file turned into a symlink", patch.File{Path: "l", Status: patch.Modified, OldMode: "100644", NewMode: "120000"}, []change.Kind{change.Symlink}},
		{"submodule added", patch.File{Path: "lib", Status: patch.Added, NewMode: "160000"}, []change.Kind{change.Submodule}},
		{"submodule moved", patch.File{Path: "lib", Status: patch.Modified, OldMode: "160000", NewMode: "160000"}, []change.Kind{change.Submodule}},
		{"submodule removed", patch.File{Path: "lib", Status: patch.Deleted, OldMode: "160000"}, []change.Kind{change.Submodule}},
		{"symlink named like a manifest", patch.File{Path: "go.mod", Status: patch.Added, NewMode: "120000"}, []change.Kind{change.Dependency, change.Symlink}},
		{"binary file with a sensitive name", patch.File{Path: "docker/Dockerfile", Status: patch.Binary}, build},
		{"renamed from a sensitive path", patch.File{Path: "docs/notes.txt", OldPath: "go.mod", Status: patch.Renamed}, dep},
		{"renamed to a sensitive path", patch.File{Path: ".github/workflows/ci.yml", OldPath: "ci.yml", Status: patch.Renamed}, ci},
		{"renamed between two kinds", patch.File{Path: "Makefile", OldPath: ".github/workflows/x.yml", Status: patch.Renamed}, []change.Kind{change.CI, change.Build}},
		{"deleted workflow", patch.File{Path: ".github/workflows/release.yml", Status: patch.Deleted}, ci},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			c := change.New([]patch.File{tc.file}, nil)
			var got []change.Kind
			if len(c.Sensitive) == 1 {
				got = c.Sensitive[0].Kinds
			}
			if len(c.Sensitive) > 1 || !slices.Equal(got, tc.want) {
				t.Errorf("sensitive = %+v, want kinds %v", c.Sensitive, tc.want)
			}
		})
	}
}

func TestSensitiveFilesStaySkippedAndListed(t *testing.T) {
	c := change.New([]patch.File{
		file("go.sum", patch.Modified, added("h1:x")),
		file("vendor/x/package.json", patch.Modified, added("{}")),
		{Path: "docker/Dockerfile", Status: patch.Binary},
		file("main.go", patch.Modified, added("package main")),
	}, map[string]string{"main.go": change.Generated})
	if got := c.Skipped; got != (change.Skipped{Lockfile: 1, Vendored: 1, Binary: 1, Generated: 1}) {
		t.Fatalf("skipped = %+v", got)
	}
	var paths []string
	for _, s := range c.Sensitive {
		paths = append(paths, s.Path)
	}
	if want := []string{"docker/Dockerfile", "go.sum", "vendor/x/package.json"}; !slices.Equal(paths, want) {
		t.Errorf("sensitive paths = %v, want %v", paths, want)
	}
}

func TestFileCapNeverDropsASensitiveFile(t *testing.T) {
	var files []patch.File
	for i := range change.MaxFiles {
		files = append(files, file(fmt.Sprintf("a/%05d.txt", i), patch.Modified, added("x")))
	}
	files = append(files,
		file("z/go.mod", patch.Modified, added("x")),
		file("z/ignored.txt", patch.Modified, added("x")),
		patch.File{Path: "z/link", Status: patch.Added, NewMode: "120000"},
		patch.File{Path: "z/Makefile", Status: patch.Deleted})
	c := change.New(files, nil)
	if c.Skipped.Large != 4 || len(c.Files) != change.MaxFiles {
		t.Fatalf("large = %d, files = %d", c.Skipped.Large, len(c.Files))
	}
	var paths []string
	for _, s := range c.Sensitive {
		paths = append(paths, s.Path)
	}
	if want := []string{"z/Makefile", "z/go.mod", "z/link"}; !slices.Equal(paths, want) {
		t.Errorf("sensitive paths = %v, want %v", paths, want)
	}
}
