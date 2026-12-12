package brief_test

import (
	"slices"
	"testing"

	"github.com/scoutbin/review/internal/brief"
	"github.com/scoutbin/review/internal/change"
	"github.com/scoutbin/review/internal/complexity"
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
		return patch.Hunk{Context: ctx, Lines: slices.Repeat([]patch.Line{{Text: "x"}}, n)}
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

func measure(cyclomatic, nesting int) *complexity.Measure {
	return &complexity.Measure{Cyclomatic: cyclomatic, Nesting: nesting}
}

func fn(name string, line int, c change.Complexity) change.Symbol {
	return change.Symbol{Status: change.SymbolModified, Kind: "function", Name: name, Start: line, Complexity: &c}
}

func complexityFacts(syms ...change.Symbol) []brief.Fact {
	f := file("a/a.go", patch.Modified, 1)
	f.Symbols = syms
	var out []brief.Fact
	for _, fact := range brief.Range(change.Change{Analyzed: true, Files: []change.File{f}}) {
		if fact.Kind == brief.Complexity {
			out = append(out, fact)
		}
	}
	return out
}

func TestComplexityFactRule(t *testing.T) {
	testcases := []struct {
		name string
		c    change.Complexity
		want string
	}{
		{"crossing warn", change.Complexity{Before: measure(8, 1), After: measure(12, 1)}, "cyclomatic 8 -> 12, crossed warn (10)"},
		{"crossing max", change.Complexity{Before: measure(18, 1), After: measure(21, 1)}, "cyclomatic 18 -> 21, crossed max (20)"},
		{"growth while over max", change.Complexity{Before: measure(21, 1), After: measure(30, 1)}, "cyclomatic 21 -> 30, over max (20)"},
		{"growth while over warn", change.Complexity{Before: measure(10, 1), After: measure(12, 1)}, "cyclomatic 10 -> 12, over warn (10)"},
		{"nesting growth while over warn", change.Complexity{Before: measure(3, 4), After: measure(3, 5)}, "nesting 4 -> 5, over warn (4)"},
		{"nesting only crossing", change.Complexity{Before: measure(3, 3), After: measure(3, 4)}, "nesting 3 -> 4, crossed warn (4)"},
		{"growth below warn", change.Complexity{Before: measure(3, 1), After: measure(9, 3)}, ""},
		{"drop within a level", change.Complexity{Before: measure(30, 1), After: measure(25, 1)}, ""},
		{"drop below a level", change.Complexity{Before: measure(14, 1), After: measure(8, 1)}, "cyclomatic 14 -> 8, below warn (10)"},
		{"new function over warn", change.Complexity{After: measure(12, 1)}, "cyclomatic 12, added, at or over warn (10)"},
		{"new function below warn", change.Complexity{After: measure(9, 3)}, ""},
		{"unmeasured", change.Complexity{Unmeasured: true}, ""},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			got := ""
			if facts := complexityFacts(fn("F", 1, tc.c)); len(facts) == 1 {
				got = facts[0].Detail
			} else if len(facts) > 1 {
				t.Fatalf("facts = %+v", facts)
			}
			if got != tc.want {
				t.Errorf("detail = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestComplexityFactsRankAgainstAPIFacts(t *testing.T) {
	var apis []change.API
	for i := range 12 {
		apis = append(apis, change.API{Status: change.SymbolAdded, Kind: "function", Name: "Added" + string(rune('A'+i)), Line: i + 1})
	}
	f := file("a/a.go", patch.Modified, 1, apis...)
	f.Symbols = []change.Symbol{
		fn("warnHigh", 90, change.Complexity{Before: measure(11, 1), After: measure(15, 1)}),
		fn("warnLow", 80, change.Complexity{Before: measure(8, 1), After: measure(12, 1)}),
		fn("maxLow", 70, change.Complexity{Before: measure(20, 1), After: measure(21, 1)}),
		fn("maxHigh", 95, change.Complexity{Before: measure(21, 1), After: measure(30, 1)}),
		fn("maxTie", 60, change.Complexity{Before: measure(21, 1), After: measure(22, 1)}),
	}
	var got []string
	for _, fact := range brief.Range(change.Change{Analyzed: true, Files: []change.File{f}}) {
		got = append(got, string(fact.Kind)+" "+fact.Symbol)
	}
	want := []string{
		"complexity function maxHigh",
		"complexity function maxTie",
		"complexity function maxLow",
		"api-added function AddedA",
	}
	if !slices.Equal(got[:4], want) {
		t.Errorf("first facts:\n%q\nwant:\n%q", got[:4], want)
	}
	if got[4+11] != "complexity function warnHigh" || got[4+12] != "complexity function warnLow" {
		t.Errorf("warn facts after the API facts: %q", got[4:])
	}
}

func TestComplexityFactsOrderByValueThenPathThenLine(t *testing.T) {
	over := change.Complexity{Before: measure(21, 1), After: measure(25, 1)}
	a := file("a/a.go", patch.Modified, 1)
	a.Symbols = []change.Symbol{fn("late", 40, over), fn("early", 10, over)}
	b := file("b/b.go", patch.Modified, 1)
	b.Symbols = []change.Symbol{fn("same", 5, over), fn("big", 50, change.Complexity{Before: measure(21, 1), After: measure(28, 1)})}
	var got []string
	for _, fact := range brief.Range(change.Change{Analyzed: true, Files: []change.File{b, a}}) {
		if fact.Kind == brief.Complexity {
			got = append(got, fact.Symbol)
		}
	}
	want := []string{"function big", "function early", "function late", "function same"}
	if !slices.Equal(got, want) {
		t.Errorf("order = %q, want %q", got, want)
	}
}

func TestTestFileComplexityRanksLast(t *testing.T) {
	prod := file("a/a.go", patch.Modified, 1)
	prod.Symbols = []change.Symbol{fn("warn", 10, change.Complexity{Before: measure(8, 1), After: measure(12, 1)})}
	tests := file("a/a_test.go", patch.Modified, 1)
	tests.Symbols = []change.Symbol{fn("TestBig", 10, change.Complexity{Before: measure(20, 1), After: measure(30, 1)})}
	large := file("docs/big.txt", patch.Modified, 5000)
	large.Parsed = false
	var got []string
	for _, f := range brief.Range(change.Change{Analyzed: true, Files: []change.File{tests, large, prod}}) {
		got = append(got, line(f))
	}
	want := []string{
		"complexity a/a.go function warn",
		"unparsed docs/big.txt ",
		"complexity a/a_test.go function TestBig",
	}
	if !slices.Equal(got, want) {
		t.Errorf("facts:\n%q\nwant:\n%q", got, want)
	}
}
