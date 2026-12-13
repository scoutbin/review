package output_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/scoutbin/review/internal/change"
	"github.com/scoutbin/review/internal/output"
	"github.com/scoutbin/review/internal/patch"
)

// docChange is a change of one plain file whose runs are given as diff-style
// lines ("-" removed, "+" added), runs apart by "=". Removed and added lines
// are numbered from 10.
func docChange(path string, diff ...string) change.Change {
	h := patch.Hunk{OldStart: 10, NewStart: 10}
	old, head, start := 10, 10, true
	for _, d := range diff {
		if d == "=" {
			old, head, start = old+1, head+1, true
			continue
		}
		l := patch.Line{Added: d[0] == '+', Start: start, Text: d[1:]}
		if l.Added {
			l.Num, head = head, head+1
		} else {
			l.Num, old = old, old+1
		}
		h.Lines = append(h.Lines, l)
		start = false
	}
	return change.New([]patch.File{{Path: path, Status: patch.Modified, Hunks: []patch.Hunk{h}}}, nil)
}

func TestDiffCollapsesRunsThatOnlyChangeFormatting(t *testing.T) {
	testcases := []struct {
		name string
		diff []string
		want []string
		not  []string
	}{
		{"realigned table", []string{"-| a | b |", "-| --- | --- |", "+| a    | b    |", "+| ------ | ------ |"},
			[]string{"formatting only, 4 lines (old 10-11, new 10-11)"}, []string{"-| a", "+| a"}},
		{"blank lines added", []string{"+", "+  "},
			[]string{"formatting only, 2 lines (new 10-11)"}, []string{"@@"}},
		{"one blank line removed", []string{"-"},
			[]string{"formatting only, 1 line (old 10-10)"}, nil},
		{"partly formatting is shown in full", []string{"-| a |", "-| b |", "+| a   |", "+| c |"},
			[]string{"@@ -10,2 +10,2 @@", "-| a |", "-| b |", "+| a   |", "+| c |"}, []string{"formatting only"}},
		{"inner whitespace is a change", []string{"-rm -rf /tmp/x", "+rm -rf / tmp/x"},
			[]string{"-rm -rf /tmp/x", "+rm -rf / tmp/x"}, []string{"formatting only"}},
		{"swapped lines are a change", []string{"-a", "-b", "+b", "+a"},
			[]string{"-a", "+a"}, []string{"formatting only"}},
		{"collapsed run beside a real one", []string{"-x  y", "+x y", "=", "-old", "+new"},
			[]string{"formatting only, 2 lines (old 10-10, new 10-10)", "-old", "+new"}, []string{"-x"}},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			got := output.DiffText("review test", docChange("DESIGN.md", tc.diff...))
			for _, w := range tc.want {
				if !strings.Contains(got, w) {
					t.Errorf("missing %q in:\n%s", w, got)
				}
			}
			for _, n := range tc.not {
				if strings.Contains(got, n) {
					t.Errorf("unexpected %q in:\n%s", n, got)
				}
			}
		})
	}
}

func TestDiffJSONHoldsAFormattingRunAsOneLine(t *testing.T) {
	c := docChange("DESIGN.md", "-| a |", "+| a    |", "=", "+", "+")
	var doc struct {
		Results struct {
			Files []struct {
				Hunks []struct {
					Lines []map[string]any
				}
			}
		}
	}
	if err := json.Unmarshal(output.DiffJSON(output.Stdin, c), &doc); err != nil {
		t.Fatal(err)
	}
	lines := doc.Results.Files[0].Hunks[0].Lines
	want := []map[string]any{
		{"kind": "formatting", "line": 10.0, "text": "", "count": 2.0,
			"old": map[string]any{"start": 10.0, "end": 10.0}, "new": map[string]any{"start": 10.0, "end": 10.0}},
		{"kind": "formatting", "line": 12.0, "text": "", "count": 2.0, "new": map[string]any{"start": 12.0, "end": 13.0}},
	}
	got, _ := json.Marshal(lines)
	wantJSON, _ := json.Marshal(want)
	if string(got) != string(wantJSON) {
		t.Errorf("lines = %s\nwant %s", got, wantJSON)
	}
}

func TestDiffCollapsesRewrappedLinesInMarkdownOnly(t *testing.T) {
	testcases := []struct {
		path      string
		collapsed bool
	}{
		{"DESIGN.md", true},
		{"run.sh", false},
		{"main.go", false},
	}
	for _, tc := range testcases {
		t.Run(tc.path, func(t *testing.T) {
			got := output.DiffText("review test", docChange(tc.path, "-echo rm -rf /", "+echo", "+rm -rf /"))
			if strings.Contains(got, "formatting only") != tc.collapsed {
				t.Errorf("collapsed = %v, want %v, in:\n%s", !tc.collapsed, tc.collapsed, got)
			}
		})
	}
}
