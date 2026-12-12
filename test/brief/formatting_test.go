package brief_test

import (
	"testing"

	"github.com/scoutbin/review/internal/brief"
	"github.com/scoutbin/review/internal/change"
	"github.com/scoutbin/review/internal/patch"
)

// changed builds a file from diff-style lines: "-" removed, "+" added and "="
// an unchanged line that ends a run.
func changed(path string, diff ...string) change.File {
	f := change.File{File: patch.File{Path: path, Status: patch.Modified}}
	h := patch.Hunk{}
	start := true
	for _, d := range diff {
		if d == "=" {
			start = true
			continue
		}
		added := d[0] == '+'
		if added {
			f.Added++
		} else {
			f.Removed++
		}
		h.Lines = append(h.Lines, patch.Line{Added: added, Start: start, Text: d[1:]})
		start = false
	}
	f.Hunks = []patch.Hunk{h}
	return f
}

func TestFormattingOnlyLinesLeaveTheSize(t *testing.T) {
	testcases := []struct {
		name string
		file change.File
		want string
	}{
		{"markdown table realigned", changed("DESIGN.md",
			"-| a | b |", "-| --- | --- |", "-| 1 | 2 |",
			"+| a      | b      |", "+| ------ | ------ |", "+| 1      | 2      |"), ""},
		{"markdown separator colon changed", changed("DESIGN.md",
			"-| a | b |", "-| --- | --- |", "+| a | b |", "+| :--- | --- |"),
			"4 lines changed, 2 formatting only, not parsed"},
		{"separator collapse is for markdown only", changed("a.txt",
			"-| --- |", "+| ------ |"), "2 lines changed, not parsed"},
		{"reindent in another language", changed("a.py",
			"-if x:", "-  run()", "+if x:", "+    run()"), ""},
		{"one line split in two", changed("a.txt",
			"-a long line of text", "+a long line", "+of text"), ""},
		{"blank lines added", changed("a.txt", "+", "+  ", "+text"),
			"3 lines changed, 2 formatting only, not parsed"},
		{"real and formatting mixed", changed("a.md",
			"-| a |", "-| b |", "+| a    |", "+| c |", "=", "+new line"),
			"5 lines changed, 2 formatting only, not parsed"},
		{"keys cancel in separate runs only", changed("a.txt",
			"-x", "=", "+ x"), "2 lines changed, not parsed"},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			var facts []brief.Fact
			for _, fact := range brief.Range(change.Change{Analyzed: true, Files: []change.File{tc.file}}) {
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
	f := changed("DESIGN.md",
		"-| a |", "-| - |", "+| a     |", "+| ----- |", "=", "-old", "+new", "+more")
	var got []brief.Fact
	for _, fact := range brief.Patch(change.Change{Files: []change.File{f}}) {
		if fact.Kind == brief.LargeFile {
			got = append(got, fact)
		}
	}
	if len(got) != 1 || got[0].Size != 3 || got[0].Detail != "7 lines changed, 4 formatting only" {
		t.Errorf("large-file facts = %+v", got)
	}
	none := changed("DESIGN.md", "-| a |", "+| a  |")
	for _, fact := range brief.Patch(change.Change{Files: []change.File{none}}) {
		if fact.Kind == brief.LargeFile {
			t.Errorf("formatting only file listed: %+v", fact)
		}
	}
}
