package output_test

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/scoutbin/review/internal/change"
	"github.com/scoutbin/review/internal/complexity"
	"github.com/scoutbin/review/internal/output"
	"github.com/scoutbin/review/internal/patch"
)

const pr = "https://github.com/o/r/pull/7"

func diff(path string) string {
	sum := sha256.Sum256([]byte(path))
	return pr + "/files#diff-" + hex.EncodeToString(sum[:])
}

// hunk is a hunk whose lines are added at the numbers, or removed when the
// numbers are negative.
func hunk(nums ...int) []patch.Hunk {
	var lines []patch.Line
	for _, n := range nums {
		lines = append(lines, patch.Line{Added: n > 0, Num: max(n, -n)})
	}
	return []patch.Hunk{{Lines: lines}}
}

func parsed(path string, hunks []patch.Hunk, api ...change.API) change.File {
	for i := range api {
		api[i].Path = path
	}
	return change.File{File: patch.File{Path: path, Status: patch.Modified, Hunks: hunks}, Added: 1, Parsed: true, API: api}
}

func unparsed(path string) change.File {
	return change.File{File: patch.File{Path: path, Status: patch.Modified}, Added: 1}
}

func added(name string, line int) change.API {
	return change.API{Status: change.SymbolAdded, Kind: "function", Name: name, Line: line}
}

func render(c change.Change, all bool, url string) string {
	return output.SummaryComment("review base..head", c, all, url)
}

func lines(s string) []string { return strings.Split(strings.TrimSuffix(s, "\n"), "\n") }

func TestSummaryCommentLayout(t *testing.T) {
	workflowFile := parsed(".github/workflows/greet.yml", hunk(1, 2, 3))
	c := change.Change{
		Analyzed: true,
		Files: []change.File{
			workflowFile,
			parsed("internal/quota/quota.go", hunk(12), added("Allow", 12)),
			parsed("internal/quota/quota_test.go", hunk(1)),
		},
		Sensitive: []change.SensitiveFile{{
			Path: ".github/workflows/greet.yml", Status: patch.Added, Kinds: []change.Kind{change.CI}, WorkflowState: change.ManifestParsed,
			Workflow: []change.WorkflowFinding{
				{Notable: true, Line: 2, Parts: change.Parts{}.Plain("trigger added: ").Value("workflow_run")},
				{Notable: true, Line: 5, Job: "greet", Parts: change.Parts{}.Plain("untrusted input in run: ").Value("github.event.head_commit.message")},
			},
		}},
	}
	want := `<!-- scoutbin/review -->
**review** ` + "`base..head`" + `: 3 files, 0 symbols changed

#### Look at

- [` + "`.github/workflows/greet.yml`" + `](<greet>) ci file, added: 2 findings
  - trigger added: ` + "`workflow_run`" + `
  - job ` + "`greet`" + `: untrusted input in run: ` + "`github.event.head_commit.message`" + `
- [` + "`internal/quota/quota.go`" + `](<quota>R12) function ` + "`Allow`" + ` exported, added

#### Counts

- API: 1 added
- Sensitive: 1 file (1 ci)
- Tests: 1 test file changed alongside 2 other files
`
	want = strings.NewReplacer("<greet>", diff(".github/workflows/greet.yml"), "<quota>", diff("internal/quota/quota.go")).Replace(want)
	if got := render(c, false, pr); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestSummaryCommentHeader(t *testing.T) {
	symbols := func(statuses ...string) []change.Symbol {
		var out []change.Symbol
		for _, s := range statuses {
			out = append(out, change.Symbol{Status: s, Kind: "function", Name: "f"})
		}
		return out
	}
	withSymbols := func(statuses ...string) change.Change {
		f := parsed("a.md", nil)
		f.Symbols = symbols(statuses...)
		return change.Change{Analyzed: true, Files: []change.File{f}}
	}
	patchOf := func(addedLines, removedLines int) change.Change {
		f := unparsed("a.md")
		f.Added, f.Removed = addedLines, removedLines
		return change.Change{Files: []change.File{f}}
	}
	skipped := withSymbols(change.SymbolAdded)
	skipped.Skipped = change.Skipped{Lockfile: 1, Binary: 2}
	testcases := []struct {
		name string
		c    change.Change
		want string
	}{
		{"added only", withSymbols(change.SymbolAdded, change.SymbolAdded), "1 file, 2 symbols changed (2 added)"},
		{"added and modified", withSymbols(change.SymbolAdded, change.SymbolModified), "1 file, 2 symbols changed (1 added, 1 modified)"},
		{"removed only", withSymbols(change.SymbolRemoved), "1 file, 1 symbol changed (1 removed)"},
		{"no symbols", withSymbols(), "1 file, 0 symbols changed"},
		{"skipped", skipped, "1 file, 1 symbol changed (1 added), skipped: 1 lockfile, 2 binary"},
		{"patch with both", patchOf(4, 2), "1 file, +4 -2"},
		{"patch with additions only", patchOf(4, 0), "1 file, +4"},
		{"patch with removals only", patchOf(0, 2), "1 file, -2"},
		{"patch without lines", patchOf(0, 0), "1 file"},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			got := lines(render(tc.c, false, ""))
			if want := "**review** `base..head`: " + tc.want; got[1] != want {
				t.Errorf("header %q, want %q", got[1], want)
			}
		})
	}
}

func TestSummaryCommentNestsFindingsUnderTheirFile(t *testing.T) {
	manifest := change.SensitiveFile{
		Path: "package.json", Status: patch.Modified, Kinds: []change.Kind{change.Dependency}, Manifest: change.ManifestParsed,
		Dependencies: []change.DependencyChange{{Name: "left-pad", Change: change.DependencyAdded, To: "github:x/y", Scope: "dependencies", Source: change.SourceGit}},
	}
	lockOnly := change.SensitiveFile{Path: "go.sum", Status: patch.Modified, Kinds: []change.Kind{change.Dependency}, LockfileOnly: true}
	action := change.SensitiveFile{
		Path: "ci/action.yml", Status: patch.Added, Kinds: []change.Kind{change.CI}, WorkflowState: change.ManifestParsed,
		Workflow: []change.WorkflowFinding{{Notable: true, Line: 3, Parts: change.Parts{}.Plain("uses not pinned to a commit: ").Value("x/y@v1")}},
	}
	c := change.Change{
		Analyzed:  true,
		Files:     []change.File{parsed("api/a.go", hunk(4), change.API{Status: change.SymbolRemoved, Kind: "function", Name: "Gone", Line: 4})},
		Sensitive: []change.SensitiveFile{action, manifest, lockOnly},
	}
	got := lines(render(c, true, ""))
	var items []string
	for _, l := range got {
		if l == "#### Counts" {
			break
		}
		if strings.HasPrefix(l, "- ") || strings.HasPrefix(l, "  - ") {
			items = append(items, l)
		}
	}
	want := []string{
		"- `ci/action.yml` ci file, added: 1 finding",
		"  - uses not pinned to a commit: `x/y@v1`",
		"- `go.sum` dependency file, modified",
		"  - lockfile changed without a manifest change",
		"- `package.json` dependency file, modified: 1 added",
		"  - `left-pad`: `dependencies`, `git` source added: `github:x/y`",
		"- `api/a.go` function `Gone` exported, removed",
		"- `api/` code changed, no test changed",
	}
	if strings.Join(items, "\n") != strings.Join(want, "\n") {
		t.Errorf("got:\n%s\nwant:\n%s", strings.Join(items, "\n"), strings.Join(want, "\n"))
	}
}

func TestSummaryCommentDetailsSplit(t *testing.T) {
	flagged := func(n int) change.Change {
		c := change.Change{Analyzed: true}
		for i := range n {
			c.Files = append(c.Files, unparsed(fmt.Sprintf("docs/f%02d.md", i)))
		}
		return c
	}
	// Eight untracked files, then a file of three findings that does not fit
	// in the two places left.
	crossing := change.Change{Analyzed: true, Sensitive: []change.SensitiveFile{{
		Path: "w.yml", Status: patch.Added, Kinds: []change.Kind{change.CI}, WorkflowState: change.ManifestParsed,
		Workflow: []change.WorkflowFinding{
			{Notable: true, Line: 1, Parts: change.Parts{}.Plain("one")},
			{Notable: true, Line: 2, Parts: change.Parts{}.Plain("two")},
			{Notable: true, Line: 3, Parts: change.Parts{}.Plain("three")},
		},
	}}}
	for i := range 8 {
		f := unparsed(fmt.Sprintf("u%d.md", i))
		f.Added, f.Untracked = 0, true
		crossing.Files = append(crossing.Files, f)
	}
	testcases := []struct {
		name        string
		c           change.Change
		all         bool
		wantHidden  int
		wantVisible int
	}{
		{"ten facts all visible", flagged(10), false, 0, 10},
		{"eleven facts hide one", flagged(11), false, 1, 10},
		{"twenty-five facts hide fifteen", flagged(25), false, 15, 10},
		{"all lists every fact", flagged(25), true, 0, 25},
		{"an item that does not fit moves whole", crossing, false, 4, 8},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			body := render(tc.c, tc.all, "")
			look, _, _ := strings.Cut(body, "#### Counts")
			before, after, hasDetails := strings.Cut(look, "<details>")
			if got := strings.Count(before, "\n- ") + strings.Count(before, "\n  - "); got != tc.wantVisible {
				t.Errorf("%d visible facts, want %d", got, tc.wantVisible)
			}
			if tc.wantHidden == 0 {
				if hasDetails {
					t.Fatalf("unexpected details block:\n%s", body)
				}
				return
			}
			summary := fmt.Sprintf("<summary>%d more to look at</summary>\n\n", tc.wantHidden)
			block, _, _ := strings.Cut(after, "</details>")
			if !strings.HasPrefix(after, summary) || !strings.HasSuffix(block, "\n\n") {
				t.Errorf("details block:\n<details>%s", after)
			}
			if got := strings.Count(block, "\n- ") + strings.Count(block, "\n  - "); got != tc.wantHidden {
				t.Errorf("%d hidden facts, want %d", got, tc.wantHidden)
			}
			if !strings.Contains(before, "\n- ") {
				t.Errorf("no visible fact before the block:\n%s", body)
			}
		})
	}
}

func TestSummaryCommentNothingFlagged(t *testing.T) {
	c := change.Change{Analyzed: true, Files: []change.File{parsed("a.md", nil)}}
	want := "<!-- scoutbin/review -->\n**review** `base..head`: 1 file, 0 symbols changed\n\n#### Look at\n\nnothing flagged\n\n#### Counts\n\n- Tests: no test file changed (1 other file)\n"
	if got := render(c, false, pr); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestSummaryCommentCountLines(t *testing.T) {
	measure := func(before, after int) *change.Complexity {
		return &change.Complexity{Before: &complexity.Measure{Cyclomatic: before}, After: &complexity.Measure{Cyclomatic: after, Nesting: 2}}
	}
	withFunctions := func(complexities ...*change.Complexity) change.Change {
		f := parsed("a.md", nil)
		for _, x := range complexities {
			f.Symbols = append(f.Symbols, change.Symbol{Status: change.SymbolModified, Kind: "function", Name: "f", Complexity: x})
		}
		return change.Change{Analyzed: true, Files: []change.File{f}}
	}
	unparsedOnly := change.Change{Analyzed: true, Unparsed: 3, Files: []change.File{parsed("a.md", nil)}}
	secrets := change.Change{Analyzed: true, Files: []change.File{parsed("a.md", nil)}, Secrets: []change.Secret{{Path: "a.md", Line: 1, Detector: "github-token", Prefix: "ghp_", Size: 40}}}
	api := change.Change{Analyzed: true, Files: []change.File{parsed("a.go", nil, added("A", 1), added("B", 2))}}
	api.Files[0].API = append(api.Files[0].API, change.API{Status: change.SymbolRemoved, Kind: "function", Name: "C", Path: "a.go"})
	testcases := []struct {
		name string
		c    change.Change
		want []string
	}{
		{"zero counts leave tests only", withFunctions(), []string{"- Tests: no test file changed (1 other file)"}},
		{"api drops zero parts", api, []string{"- API: 2 added, 1 removed", "- Tests: no test file changed (1 other file)"}},
		{"cyclomatic drops a zero side", withFunctions(measure(3, 5), measure(2, 6)), []string{
			"- Tests: no test file changed (1 other file)", "- Complexity: 2 functions changed, cyclomatic +6, max nesting 2"}},
		{"cyclomatic keeps both sides", withFunctions(measure(3, 5), measure(6, 2)), []string{
			"- Tests: no test file changed (1 other file)", "- Complexity: 2 functions changed, cyclomatic +2 -4, max nesting 2"}},
		{"unparsed", unparsedOnly, []string{"- Tests: no test file changed (1 other file)", "- Unparsed: 3 files"}},
		{"secrets by detector", secrets, []string{"- Secrets: 1 (1 github-token)", "- Tests: no test file changed (1 other file)"}},
		{"a patch has no api or complexity", change.Change{Files: []change.File{unparsed("a.md")}}, []string{
			"- Tests: no test file changed (1 other file)", "- Note: symbols, API and complexity need a git range"}},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			body := render(tc.c, false, "")
			_, counts, _ := strings.Cut(body, "#### Counts\n\n")
			if got := strings.TrimSuffix(counts, "\n"); got != strings.Join(tc.want, "\n") {
				t.Errorf("got:\n%s\nwant:\n%s", got, strings.Join(tc.want, "\n"))
			}
			for _, never := range []string{"none", "no changes", "no functions changed", "next:", "shown as plain hunks"} {
				if strings.Contains(counts, never) {
					t.Errorf("counts say %q:\n%s", never, counts)
				}
			}
		})
	}
}

func TestSummaryCommentLinks(t *testing.T) {
	renamed := parsed("new.go", hunk(-5), change.API{Status: change.SymbolRemoved, Kind: "function", Name: "Gone", Line: 5})
	renamed.OldPath = "old.go"
	removedElsewhere := parsed("c.go", hunk(-9), change.API{Status: change.SymbolRemoved, Kind: "function", Name: "Gone", Line: 5})
	secret := parsed("s.go", hunk(3))
	testcases := []struct {
		name string
		c    change.Change
		url  string
		want string
	}{
		{"added line links R", change.Change{Analyzed: true, Files: []change.File{parsed("a.go", hunk(12), added("A", 12))}}, pr,
			"- [`a.go`](" + diff("a.go") + "R12) function `A` exported, added"},
		{"unchanged line links the file", change.Change{Analyzed: true, Files: []change.File{parsed("a.go", hunk(13), added("A", 12))}}, pr,
			"- [`a.go`](" + diff("a.go") + ") function `A` exported, added"},
		{"a removed line is not a new line", change.Change{Analyzed: true, Files: []change.File{parsed("a.go", hunk(-12), added("A", 12))}}, pr,
			"- [`a.go`](" + diff("a.go") + ") function `A` exported, added"},
		{"old side links the old path with L", change.Change{Analyzed: true, Files: []change.File{renamed}}, pr,
			"- [`new.go`](" + diff("old.go") + "L5) function `Gone` exported, removed"},
		{"old side line that was not removed links the file", change.Change{Analyzed: true, Files: []change.File{removedElsewhere}}, pr,
			"- [`c.go`](" + diff("c.go") + ") function `Gone` exported, removed"},
		{"a directory has no link", change.Change{Analyzed: true, Files: []change.File{parsed("pkg/a.go", nil)}}, pr,
			"- `pkg/` code changed, no test changed"},
		{"no url, no link", change.Change{Analyzed: true, Files: []change.File{parsed("a.go", hunk(12), added("A", 12))}}, "",
			"- `a.go` function `A` exported, added"},
		{"a credential links its line", change.Change{Analyzed: true, Files: []change.File{secret},
			Secrets: []change.Secret{{Path: "s.go", Line: 3, Detector: "github-token", Prefix: "ghp_", Size: 40}}}, pr,
			"- [`s.go`](" + diff("s.go") + "R3) secret on line 3: github-token (`ghp_`..., 40 chars)"},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			got := lines(render(tc.c, false, tc.url))
			if i := slicesIndex(got, "#### Look at"); got[i+2] != tc.want {
				t.Errorf("got  %s\nwant %s", got[i+2], tc.want)
			}
		})
	}
}

func slicesIndex(s []string, v string) int {
	for i := range s {
		if s[i] == v {
			return i
		}
	}
	return -1
}

func TestSummaryCommentCodeSpans(t *testing.T) {
	testcases := []struct {
		name  string
		value string
		want  string
	}{
		{"plain", "a.go", "`a.go`"},
		{"inner backtick", "a`b", "``a`b``"},
		{"longest run wins", "a``b`c", "```a``b`c```"},
		{"leading backtick is padded", "`a", "`` `a ``"},
		{"trailing backtick is padded", "a`", "`` a` ``"},
		{"only spaces are padded", "  ", "`    `"},
		{"empty", "", "(empty)"},
		{"control characters are escaped", "a\nb\x1b[0m", "`a\\nb\\x1b[0m`"},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			c := change.Change{Analyzed: true, Files: []change.File{parsed("a.go", nil)}, Sensitive: []change.SensitiveFile{{
				Path: "p.json", Status: patch.Modified, Kinds: []change.Kind{change.Dependency}, Manifest: change.ManifestNotParsed, Reason: tc.value}}}
			want := "- `p.json` dependency file, modified: not parsed: " + tc.want
			if tc.value == "" {
				want = "- `p.json` dependency file, modified: not parsed"
			}
			if got := render(c, false, ""); !strings.Contains(got, "\n"+want+"\n") {
				t.Errorf("got:\n%s\nwant line %s", got, want)
			}
		})
	}
}

func TestSummaryCommentSizeCut(t *testing.T) {
	const limit = 60000
	files := func(n int) change.Change {
		c := change.Change{Analyzed: true}
		for i := range n {
			c.Files = append(c.Files, unparsed(fmt.Sprintf("docs/%s%05d.md", strings.Repeat("d", 200), i)))
		}
		return c
	}
	testcases := []struct {
		name    string
		files   int
		all     bool
		wantCut bool
	}{
		{"under the cap", 100, false, false},
		{"over the cap", 2000, false, true},
		{"over the cap with all", 2000, true, true},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			body := render(files(tc.files), tc.all, pr)
			if len(body) > limit {
				t.Fatalf("body is %d bytes", len(body))
			}
			shown := strings.Count(body, "\n- [")
			cut := regexp.MustCompile(`\nand (\d+) more, not shown \(60,000 byte limit\)\n`).FindStringSubmatch(body)
			if !tc.wantCut {
				if cut != nil {
					t.Fatalf("unexpected cut: %q", cut[0])
				}
				return
			}
			if cut == nil || cut[1] != fmt.Sprint(tc.files-shown) {
				t.Fatalf("%d shown of %d, cut line %q", shown, tc.files, cut)
			}
			wantLast := fmt.Sprintf("%05d.md`](", shown-1)
			if !strings.Contains(lastItemOf(body), wantLast) {
				t.Errorf("last item is not number %d: %q", shown-1, lastItemOf(body))
			}
			if !strings.Contains(body, "\n\n"+cut[0][1:]+"\n#### Counts\n") {
				t.Errorf("cut line is not its own paragraph before the counts")
			}
			if !strings.HasSuffix(body, "#### Counts\n\n- Tests: no test file changed (2000 other files)\n") {
				t.Errorf("counts missing or changed")
			}
		})
	}
}

func lastItemOf(body string) string {
	var last string
	for _, l := range lines(body) {
		if strings.HasPrefix(l, "- [") {
			last = l
		}
	}
	return last
}

var hostile = []string{"@user", "<img src=x>", "[x](https://evil)", "`a`", "**b**", "#1", "https://evil.example", "|"}

// stripSpans removes every code span, a run of backticks to the next run of the
// same length.
func stripSpans(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		if s[i] != '`' {
			b.WriteByte(s[i])
			i++
			continue
		}
		n := 0
		for i+n < len(s) && s[i+n] == '`' {
			n++
		}
		fence := s[i : i+n]
		end := -1
		for j := i + n; j < len(s); {
			if s[j] != '`' {
				j++
				continue
			}
			m := 0
			for j+m < len(s) && s[j+m] == '`' {
				m++
			}
			if m == n {
				end = j + m
				break
			}
			j += m
		}
		if end < 0 {
			b.WriteString(fence)
			i += n
			continue
		}
		i = end
	}
	return b.String()
}

func TestSummaryCommentValuesStayInCodeSpans(t *testing.T) {
	c := change.Change{Analyzed: true}
	for _, h := range hostile {
		path := "d/" + h + ".go"
		f := parsed(path, hunk(1), added(h, 1))
		f.Symbols = []change.Symbol{{Status: change.SymbolAdded, Kind: "function", Name: h}}
		c.Files = append(c.Files, f)
		c.Sensitive = append(c.Sensitive,
			change.SensitiveFile{Path: ".github/workflows/" + h + ".yml", Status: patch.Added, Kinds: []change.Kind{change.CI}, WorkflowState: change.ManifestParsed,
				Workflow: []change.WorkflowFinding{{Notable: true, Line: 1, Job: h, Parts: change.Parts{}.Plain("untrusted input in run: ").Value(h)}}},
			change.SensitiveFile{Path: h + "/package.json", Status: patch.Modified, Kinds: []change.Kind{change.Dependency}, Manifest: change.ManifestParsed,
				Dependencies: []change.DependencyChange{{Name: h, Change: change.DependencyAdded, To: h, Scope: "dependencies", Source: change.SourceGit, Origin: h}}},
			change.SensitiveFile{Path: h + "/package-lock.json", Status: patch.Modified, Kinds: []change.Kind{change.Dependency}, Manifest: change.ManifestNotParsed, Reason: "yaml: " + h},
		)
	}
	for _, url := range []string{pr, ""} {
		body := render(c, true, url)
		outside := stripSpans(body)
		for _, h := range hostile {
			if !strings.Contains(body, h) {
				t.Errorf("%q is not in the body, the test checks nothing", h)
			}
			if strings.Contains(outside, h) {
				t.Errorf("url %q: %q is outside a code span:\n%s", url, h, outside)
			}
		}
		if strings.ContainsAny(outside, "`") {
			t.Errorf("a backtick is left outside the spans:\n%s", outside)
		}
	}
}
