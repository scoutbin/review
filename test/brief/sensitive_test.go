package brief_test

import (
	"slices"
	"testing"

	"github.com/scoutbin/review/internal/brief"
	"github.com/scoutbin/review/internal/change"
	"github.com/scoutbin/review/internal/patch"
)

func TestSensitiveFactsRankRightAfterUntracked(t *testing.T) {
	untracked := file("new.txt", patch.Added, 1)
	untracked.Untracked = true
	workflow := file(".github/workflows/lint.yml", patch.Modified, 4)
	workflow.Parsed = false
	c := change.New([]patch.File{
		{Path: ".github/workflows/lint.yml", Status: patch.Modified},
		{Path: ".github/workflows/ci.yml", Status: patch.Deleted, OldMode: "100644"},
		{Path: "go.sum", Status: patch.Modified},
	}, nil)
	c.Analyzed = true
	c.Files = []change.File{
		file("a/a.go", patch.Modified, 1, change.API{Status: change.SymbolRemoved, Kind: "function", Name: "Gone", Line: 9}),
		untracked,
		workflow,
	}
	testcases := []struct {
		name  string
		facts []brief.Fact
		want  []string
	}{
		{"range", brief.Range(c), []string{
			"untracked new.txt ",
			"sensitive .github/workflows/ci.yml ",
			"sensitive .github/workflows/lint.yml ",
			"sensitive go.sum ",
			"api-removed a/a.go function Gone",
			"untested a/ ",
		}},
		{"patch", brief.Patch(c), []string{
			"sensitive .github/workflows/ci.yml ",
			"sensitive .github/workflows/lint.yml ",
			"sensitive go.sum ",
			"untested a/ ",
			"large-file .github/workflows/lint.yml ",
			"large-file a/a.go ",
			"large-file new.txt ",
		}},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			var got []string
			for _, f := range tc.facts {
				got = append(got, line(f))
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("facts:\n%q\nwant:\n%q", got, tc.want)
			}
		})
	}
}

func TestSensitiveDetail(t *testing.T) {
	testcases := []struct {
		name string
		file patch.File
		want string
	}{
		{"modified dependency", patch.File{Path: "go.mod", Status: patch.Modified}, "dependency file, modified"},
		{"deleted workflow", patch.File{Path: ".github/workflows/ci.yml", Status: patch.Deleted}, "ci file, deleted"},
		{"renamed", patch.File{Path: "notes.txt", OldPath: "go.mod", Status: patch.Renamed}, "dependency file, renamed"},
		{"binary", patch.File{Path: "Dockerfile", Status: patch.Binary}, "build file, modified"},
		{"mode only", patch.File{Path: "tool.sh", Status: patch.ModeOnly, OldMode: "100644", NewMode: "100755"}, "mode 100644 -> 100755"},
		{"mode only of a sensitive path", patch.File{Path: "Makefile", Status: patch.ModeOnly, OldMode: "100644", NewMode: "100755"}, "build file, mode 100644 -> 100755"},
		{"mode and content", patch.File{Path: "Makefile", Status: patch.Modified, OldMode: "100644", NewMode: "100755"}, "build file, mode 100644 -> 100755, modified"},
		{"added executable", patch.File{Path: "run.sh", Status: patch.Added, NewMode: "100755"}, "executable, added"},
		{"symlink added", patch.File{Path: "l", Status: patch.Added, NewMode: "120000"}, "symlink, added"},
		{"symlink changed", patch.File{Path: "l", Status: patch.Modified, OldMode: "120000", NewMode: "120000"}, "symlink, changed"},
		{"symlink removed", patch.File{Path: "l", Status: patch.Deleted, OldMode: "120000"}, "symlink, removed"},
		{"submodule changed", patch.File{Path: "lib", Status: patch.Modified, OldMode: "160000", NewMode: "160000"}, "submodule, changed"},
		{"submodule removed", patch.File{Path: "lib", Status: patch.Deleted, OldMode: "160000"}, "submodule, removed"},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			facts := brief.Patch(change.New([]patch.File{tc.file}, nil))
			if i := slices.IndexFunc(facts, func(f brief.Fact) bool { return f.Kind == brief.Sensitive }); i < 0 || facts[i].Detail != tc.want {
				t.Errorf("facts = %+v, want detail %q", facts, tc.want)
			}
		})
	}
}
