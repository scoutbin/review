package brief_test

import (
	"slices"
	"testing"

	"github.com/scoutbin/review/internal/brief"
	"github.com/scoutbin/review/internal/change"
	"github.com/scoutbin/review/internal/patch"
)

func file(path string, status patch.Status, lines int, api ...change.API) change.File {
	for i := range api {
		api[i].Path = path
	}
	return change.File{File: patch.File{Path: path, Status: status}, Added: lines, Parsed: true, API: api}
}

func line(f brief.Fact) string {
	return string(f.Kind) + " " + f.Path + " " + f.Symbol
}

func TestRangeRanksByKindThenPathThenLine(t *testing.T) {
	removed := change.API{Status: change.SymbolRemoved, Kind: "function", Name: "Gone", Line: 9}
	changed := change.API{Status: change.APIChanged, Kind: "method", Container: "Store", Name: "New", Line: 4}
	added := change.API{Status: change.SymbolAdded, Kind: "function", Name: "Fresh", Line: 2}
	unparsed := file("docs/a.md", patch.Modified, 3)
	unparsed.Parsed = false
	bigger := file("docs/b.md", patch.Modified, 8)
	bigger.Parsed = false
	c := change.Change{Analyzed: true, Files: []change.File{
		file("z/z.go", patch.Added, 1, added),
		unparsed,
		bigger,
		file("m/m.go", patch.Modified, 1, changed, removed),
		file("a/a.go", patch.Modified, 1, change.API{Status: change.SymbolRemoved, Kind: "function", Name: "Early", Line: 20}, removed),
	}}
	want := []string{
		"api-removed a/a.go function Gone",
		"api-removed a/a.go function Early",
		"api-removed m/m.go function Gone",
		"api-changed m/m.go method Store.New",
		"api-added z/z.go function Fresh",
		"untested a/ ",
		"untested m/ ",
		"untested z/ ",
		"unparsed docs/b.md ",
		"unparsed docs/a.md ",
	}
	var got []string
	for _, f := range brief.Range(c) {
		got = append(got, line(f))
	}
	if !slices.Equal(got, want) {
		t.Errorf("facts:\n%q\nwant:\n%q", got, want)
	}
}

func TestUntestedFollowsTheTestMapping(t *testing.T) {
	testcases := []struct {
		name  string
		files []string
		want  []string
	}{
		{"no test", []string{"internal/app/app.go"}, []string{"internal/app/"}},
		{"co-located test", []string{"internal/app/app.go", "internal/app/app_test.go"}, nil},
		{"mirrored test dir", []string{"internal/app/app.go", "test/app/app_test.go"}, nil},
		{"test of another package", []string{"internal/app/app.go", "test/other/x_test.go"}, []string{"internal/app/"}},
		{"root package", []string{"main.go"}, []string{"./"}},
		{"root package with a root test", []string{"main.go", "main_test.go"}, nil},
		{"non-code files do not count", []string{"docs/guide.md", "config/app.yml"}, nil},
		{"a test file alone is not untested", []string{"internal/app/app_test.go"}, nil},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			c := change.Change{Analyzed: true}
			for _, p := range tc.files {
				c.Files = append(c.Files, file(p, patch.Modified, 1))
			}
			var got []string
			for _, f := range brief.Range(c) {
				if f.Kind == brief.Untested {
					got = append(got, f.Path)
				}
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("untested = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestDeletedFilesLeaveTheFacts(t *testing.T) {
	gone := file("gone/gone.go", patch.Deleted, 0, change.API{Status: change.SymbolRemoved, Kind: "function", Name: "Gone", Line: 1})
	if facts := brief.Range(change.Change{Analyzed: true, Files: []change.File{gone}}); len(facts) != 0 {
		t.Errorf("facts = %+v", facts)
	}
}

func TestPatchFacts(t *testing.T) {
	hunk := func(ctx string, n int) patch.Hunk {
		return patch.Hunk{Context: ctx, Lines: make([]patch.Line, n)}
	}
	big := file("big.go", patch.Modified, 9)
	big.Hunks = []patch.Hunk{hunk("func Big()", 4), hunk("func Big()", 3), hunk("func Small()", 2)}
	mode := file("run.sh", patch.ModeOnly, 0)
	small := file("small.txt", patch.Modified, 1)
	got := brief.Patch(change.Change{Files: []change.File{small, mode, big}})
	want := []string{
		"untested ./ ",
		"large-function big.go func Big()",
		"large-function big.go func Small()",
		"large-file big.go ",
		"large-file small.txt ",
	}
	var lines []string
	for _, f := range got {
		lines = append(lines, line(f))
	}
	if !slices.Equal(lines, want) {
		t.Errorf("facts:\n%q\nwant:\n%q", lines, want)
	}
	if got[1].Detail != "7 lines changed" {
		t.Errorf("function detail = %q", got[1].Detail)
	}
}
