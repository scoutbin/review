package brief_test

import (
	"testing"

	"github.com/scoutbin/review/internal/brief"
	"github.com/scoutbin/review/internal/change"
	"github.com/scoutbin/review/internal/patch"
)

// changed builds a change of one file from diff-style lines: "-" removed, "+"
// added and "=" an unchanged line that ends a run.
func changed(path string, diff ...string) change.Change {
	h := patch.Hunk{}
	start := true
	for _, d := range diff {
		if d == "=" {
			start = true
			continue
		}
		h.Lines = append(h.Lines, patch.Line{Added: d[0] == '+', Start: start, Text: d[1:]})
		start = false
	}
	c := change.New([]patch.File{{Path: path, Status: patch.Modified, Hunks: []patch.Hunk{h}}}, nil)
	c.Analyzed = true
	return c
}

func TestFormattingOnlyLinesLeaveTheSize(t *testing.T) {
	testcases := []struct {
		name string
		file change.Change
		want string
	}{
		{"markdown table realigned", changed("DESIGN.md",
			"-| a | b |", "-| --- | --- |", "-| 1 | 2 |",
			"+| a      | b      |", "+| ------ | ------ |", "+| 1      | 2      |"), ""},
		{"separator spacing and dash count", changed("a.md",
			"-| --- | :---: |", "+|---|:-----:|"), ""},
		{"markdown separator colon changed", changed("DESIGN.md",
			"-| a | b |", "-| --- | --- |", "+| a | b |", "+| :--- | --- |"),
			"4 lines changed (2 formatting only), not parsed"},
		{"separator collapse is for markdown only", changed("a.txt",
			"-| --- |", "+| ------ |"), "2 lines changed, not parsed"},
		{"whitespace inside a line is meaning", changed("run.sh",
			"-rm -rf /tmp/x", "+rm -rf / tmp/x"), "2 lines changed, not parsed"},
		{"inner runs of space collapse", changed("run.sh",
			"-rm   -rf /tmp/x", "+rm -rf\t/tmp/x"), ""},
		{"reindent in go", changed("a.go",
			"-if x {", "-\trun()", "+if x {", "+        run()"), ""},
		{"reindent in python", changed("a.py",
			"-if x:", "-  run()", "+if x:", "+    run()"),
			"4 lines changed (2 formatting only), not parsed"},
		{"reindent in yaml", changed("ci.YAML",
			"-a:", "-  b: 1", "+a:", "+    b: 1"),
			"4 lines changed (2 formatting only), not parsed"},
		{"reindent in a make include", changed("rules.mk",
			"-all:", "-\tgo build", "+all:", "+    go build"),
			"4 lines changed (2 formatting only), not parsed"},
		{"one line split in two", changed("a.txt",
			"-a long line of text", "+a long line", "+of text"), ""},
		{"blank lines added", changed("a.txt", "+", "+  ", "+text"),
			"3 lines changed (2 formatting only), not parsed"},
		{"real and formatting mixed", changed("a.md",
			"-| a |", "-| b |", "+| a    |", "+| c |", "=", "+new line"),
			"5 lines changed (2 formatting only), not parsed"},
		{"keys cancel in separate runs only", changed("a.txt",
			"-x", "=", "+ x"), "2 lines changed, not parsed"},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			var facts []brief.Fact
			for _, fact := range brief.Range(tc.file) {
				if fact.Kind == brief.Unparsed {
					facts = append(facts, fact)
				}
			}
			if tc.want == "" {
				if len(facts) != 0 {
					t.Fatalf("facts = %v, want none", facts)
				}
				return
			}
			if len(facts) != 1 || facts[0].Detail != tc.want {
				t.Errorf("facts = %v, want detail %q", facts, tc.want)
			}
		})
	}
}

func TestLargeFileSizeLeavesFormattingOnlyLines(t *testing.T) {
	c := changed("DESIGN.md",
		"-| a |", "-| - |", "+| a     |", "+| ----- |", "=", "-old", "+new", "+more")
	var got []brief.Fact
	for _, fact := range brief.Patch(c) {
		if fact.Kind == brief.LargeFile {
			got = append(got, fact)
		}
	}
	if len(got) != 1 || got[0].Size != 3 || got[0].Detail != "7 lines changed (4 formatting only)" {
		t.Errorf("large-file facts = %+v", got)
	}
	none := changed("DESIGN.md", "-| a |", "+| a  |")
	for _, fact := range brief.Patch(none) {
		if fact.Kind == brief.LargeFile {
			t.Errorf("formatting only file listed: %+v", fact)
		}
	}
}
