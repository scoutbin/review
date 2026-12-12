package patch_test

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/scoutbin/review/internal/patch"
)

func lines(l ...string) string { return strings.Join(l, "\n") + "\n" }

func TestParse(t *testing.T) {
	testcases := []struct {
		name  string
		patch string
		want  []patch.File
	}{
		{
			name: "modified file keeps changed lines with numbers and the nearest context line on each side",
			patch: lines(
				"diff --git a/main.go b/main.go",
				"index 83db48f..bf2a3c1 100644",
				"--- a/main.go",
				"+++ b/main.go",
				"@@ -3,5 +3,6 @@ func run() {",
				" a",
				" b",
				"-old",
				"+new",
				"+extra",
				" c",
				" d",
				"@@ -20 +21 @@",
				"-x",
				"\\ No newline at end of file",
				"+y",
				"\\ No newline at end of file",
			),
			want: []patch.File{{Path: "main.go", Status: patch.Modified, OldOID: "83db48f", NewOID: "bf2a3c1", OldMode: "100644", NewMode: "100644", Hunks: []patch.Hunk{
				{OldStart: 4, NewStart: 4, Context: "func run() {", Lines: []patch.Line{
					{Start: true, Num: 5, Text: "old", Before: &patch.Context{Old: 4, New: 4, Text: "b"}}, {Added: true, Num: 5, Text: "new"},
					{Added: true, Num: 6, Text: "extra", After: &patch.Context{Old: 6, New: 7, Text: "c"}},
				}},
				{OldStart: 20, NewStart: 21, Lines: []patch.Line{{Start: true, NoNewline: true, Num: 20, Text: "x"}, {Added: true, NoNewline: true, Num: 21, Text: "y"}}},
			}}},
		},
		{
			name: "the no newline marker flags the changed or context line before it",
			patch: lines(
				"diff --git a/f b/f",
				"--- a/f",
				"+++ b/f",
				"@@ -1,2 +1,2 @@",
				"-a",
				"+b",
				" c",
				"\\ No newline at end of file",
				"@@ -9 +9,2 @@",
				" d",
				"+e",
				"\\ No newline at end of file",
			),
			want: []patch.File{{Path: "f", Status: patch.Modified, Hunks: []patch.Hunk{
				{OldStart: 1, NewStart: 1, Lines: []patch.Line{{Start: true, Num: 1, Text: "a"}, {Added: true, Num: 1, Text: "b", After: &patch.Context{Old: 2, New: 2, Text: "c", NoNewline: true}}}},
				{OldStart: 9, NewStart: 9, Lines: []patch.Line{{Added: true, Start: true, NoNewline: true, Num: 10, Text: "e", Before: &patch.Context{Old: 9, New: 9, Text: "d"}}}},
			}}},
		},
		{
			name: "zero length hunk numbers lines after the start",
			patch: lines(
				"diff --git a/f b/f",
				"--- a/f",
				"+++ b/f",
				"@@ -5,0 +6,2 @@",
				"+one",
				"+two",
				"@@ -9,2 +10,0 @@",
				"-three",
				"-four",
			),
			want: []patch.File{{Path: "f", Status: patch.Modified, Hunks: []patch.Hunk{
				{OldStart: 5, NewStart: 6, Lines: []patch.Line{{Added: true, Start: true, Num: 6, Text: "one"}, {Added: true, Num: 7, Text: "two"}}},
				{OldStart: 9, NewStart: 10, Lines: []patch.Line{{Start: true, Num: 9, Text: "three"}, {Num: 10, Text: "four"}}},
			}}},
		},
		{
			name: "added and deleted files",
			patch: lines(
				"diff --git a/new.txt b/new.txt",
				"new file mode 100644",
				"index 0000000..e69de29",
				"--- /dev/null",
				"+++ b/new.txt",
				"@@ -0,0 +1 @@",
				"+hello",
				"diff --git a/gone.txt b/gone.txt",
				"deleted file mode 100644",
				"index e69de29..0000000",
				"--- a/gone.txt",
				"+++ /dev/null",
				"@@ -1 +0,0 @@",
				"-bye",
				"diff --git a/empty b/empty",
				"new file mode 100644",
				"index 0000000..e69de29",
			),
			want: []patch.File{
				{Path: "new.txt", Status: patch.Added, OldOID: "0000000", NewOID: "e69de29", NewMode: "100644", Hunks: []patch.Hunk{{NewStart: 1, Lines: []patch.Line{{Added: true, Start: true, Num: 1, Text: "hello"}}}}},
				{Path: "gone.txt", Status: patch.Deleted, OldOID: "e69de29", NewOID: "0000000", OldMode: "100644", Hunks: []patch.Hunk{{OldStart: 1, Lines: []patch.Line{{Start: true, Num: 1, Text: "bye"}}}}},
				{Path: "empty", Status: patch.Added, OldOID: "0000000", NewOID: "e69de29", NewMode: "100644"},
			},
		},
		{
			name: "pure rename, rename with edit and mode change",
			patch: lines(
				"diff --git a/old name.go b/new name.go",
				"similarity index 100%",
				"rename from old name.go",
				"rename to new name.go",
				"diff --git a/a.go b/b.go",
				"similarity index 90%",
				"rename from a.go",
				"rename to b.go",
				"index 1..2 100644",
				"--- a/a.go",
				"+++ b/b.go",
				"@@ -1 +1 @@",
				"-x",
				"+y",
				"diff --git a/run.sh b/run.sh",
				"old mode 100644",
				"new mode 100755",
			),
			want: []patch.File{
				{Path: "new name.go", OldPath: "old name.go", Status: patch.Renamed},
				{Path: "b.go", OldPath: "a.go", Status: patch.Renamed, OldOID: "1", NewOID: "2", OldMode: "100644", NewMode: "100644", Hunks: []patch.Hunk{
					{OldStart: 1, NewStart: 1, Lines: []patch.Line{{Start: true, Num: 1, Text: "x"}, {Added: true, Num: 1, Text: "y"}}},
				}},
				{Path: "run.sh", Status: patch.ModeOnly, OldMode: "100644", NewMode: "100755"},
			},
		},
		{
			name: "binary files",
			patch: lines(
				"diff --git a/logo.png b/logo.png",
				"index 1..2 100644",
				"Binary files a/logo.png and b/logo.png differ",
				"diff --git a/blob b/blob",
				"new file mode 100644",
				"index 0000000..1",
				"GIT binary patch",
				"literal 4",
				"LcmZQz|D6Er0RR91",
				"",
				"literal 0",
				"HcmV?d00001",
				"",
				"diff --git a/after b/after",
				"--- a/after",
				"+++ b/after",
				"@@ -1 +1 @@",
				"-1",
				"+2",
			),
			want: []patch.File{
				{Path: "logo.png", Status: patch.Binary, OldOID: "1", NewOID: "2", OldMode: "100644", NewMode: "100644"},
				{Path: "blob", Status: patch.Binary, OldOID: "0000000", NewOID: "1", NewMode: "100644"},
				{Path: "after", Status: patch.Modified, Hunks: []patch.Hunk{
					{OldStart: 1, NewStart: 1, Lines: []patch.Line{{Start: true, Num: 1, Text: "1"}, {Added: true, Num: 1, Text: "2"}}},
				}},
			},
		},
		{
			name: "quoted paths with C escapes",
			patch: lines(
				`diff --git "a/caf\303\251 \"x\".txt" "b/caf\303\251 \"x\".txt"`,
				`--- "a/caf\303\251 \"x\".txt"`,
				`+++ "b/caf\303\251 \"x\".txt"`,
				"@@ -1 +1 @@",
				"-a",
				"+b",
				`diff --git "a/tab\there" "b/tab\there"`,
				"old mode 100644",
				"new mode 100755",
			),
			want: []patch.File{
				{Path: "café \"x\".txt", Status: patch.Modified, Hunks: []patch.Hunk{
					{OldStart: 1, NewStart: 1, Lines: []patch.Line{{Start: true, Num: 1, Text: "a"}, {Added: true, Num: 1, Text: "b"}}},
				}},
				{Path: "tab\there", Status: patch.ModeOnly, OldMode: "100644", NewMode: "100755"},
			},
		},
		{
			name: "path with spaces whose header is ambiguous",
			patch: lines(
				"diff --git a/my dir/a b.txt b/my dir/a b.txt",
				"--- a/my dir/a b.txt\t",
				"+++ b/my dir/a b.txt\t",
				"@@ -1 +1 @@",
				"-a",
				"+b",
			),
			want: []patch.File{{Path: "my dir/a b.txt", Status: patch.Modified, Hunks: []patch.Hunk{
				{OldStart: 1, NewStart: 1, Lines: []patch.Line{{Start: true, Num: 1, Text: "a"}, {Added: true, Num: 1, Text: "b"}}},
			}}},
		},
		{
			name: "plain diff -u with timestamps and /dev/null",
			patch: lines(
				"diff -u old/a.txt new/a.txt",
				"--- old/a.txt\t2026-01-02 10:00:00.000000000 +0000",
				"+++ new/a.txt\t2026-01-02 11:00:00.000000000 +0000",
				"@@ -1,2 +1,2 @@ section",
				" keep",
				"-one",
				"+two",
				"--- /dev/null\t2026-01-02 11:00:00.000000000 +0000",
				"+++ new/b.txt\t2026-01-02 11:00:00.000000000 +0000",
				"@@ -0,0 +1 @@",
				"+fresh",
				"--- old/c.txt\t2026-01-02 11:00:00.000000000 +0000",
				"+++ /dev/null\t2026-01-02 11:00:00.000000000 +0000",
				"@@ -1 +0,0 @@",
				"-stale",
				"Binary files old/d.bin and new/d.bin differ",
			),
			want: []patch.File{
				{Path: "new/a.txt", Status: patch.Modified, Hunks: []patch.Hunk{
					{OldStart: 1, NewStart: 1, Context: "section", Lines: []patch.Line{{Start: true, Num: 2, Text: "one", Before: &patch.Context{Old: 1, New: 1, Text: "keep"}}, {Added: true, Num: 2, Text: "two"}}},
				}},
				{Path: "new/b.txt", Status: patch.Added, Hunks: []patch.Hunk{{NewStart: 1, Lines: []patch.Line{{Added: true, Start: true, Num: 1, Text: "fresh"}}}}},
				{Path: "old/c.txt", Status: patch.Deleted, Hunks: []patch.Hunk{{OldStart: 1, Lines: []patch.Line{{Start: true, Num: 1, Text: "stale"}}}}},
				{Path: "new/d.bin", OldPath: "old/d.bin", Status: patch.Binary},
			},
		},
		{
			name: "text before the first file and a removed line that looks like a header",
			patch: lines(
				"From 1234 Mon Sep 17 00:00:00 2001",
				"Subject: [PATCH] x",
				"",
				"---",
				" f | 2 +-",
				"",
				"diff --git a/f b/f",
				"--- a/f",
				"+++ b/f",
				"@@ -1,2 +1,2 @@",
				"--- a",
				"+++ b",
				" same",
				"-- ",
				"2.40.0",
			),
			want: []patch.File{{Path: "f", Status: patch.Modified, Hunks: []patch.Hunk{
				{OldStart: 1, NewStart: 1, Lines: []patch.Line{{Start: true, Num: 1, Text: "-- a"}, {Added: true, Num: 1, Text: "++ b", After: &patch.Context{Old: 2, New: 2, Text: "same"}}}},
			}}},
		},
		{name: "empty input has no files", patch: "", want: nil},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := patch.Parse(tc.patch)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got  %+v\nwant %+v", got, tc.want)
			}
			crlf, err := patch.Parse(strings.ReplaceAll(tc.patch, "\n", "\r\n"))
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(crlf, tc.want) {
				t.Errorf("CRLF got  %+v\nwant %+v", crlf, tc.want)
			}
		})
	}
}

func TestParseErrors(t *testing.T) {
	testcases := []struct {
		name  string
		patch string
		want  string
	}{
		{"hunk ends early", lines("--- a/f", "+++ b/f", "@@ -1,3 +1,3 @@", " a", "-b"), "hunk ends early"},
		{"bad hunk header", lines("--- a/f", "+++ b/f", "@@ nonsense @@"), "bad hunk header"},
		{"hunk outside a file", lines("@@ -1 +1 @@", "-a", "+b"), "hunk outside a file"},
		{"unknown line in hunk", lines("--- a/f", "+++ b/f", "@@ -1 +1 @@", "?a", "+b"), "unexpected line in hunk"},
		{"more removed lines than the header counts", lines("--- a/f", "+++ b/f", "@@ -1 +1 @@", "-a", "-b", "+c"), "unexpected line in hunk"},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := patch.Parse(tc.patch)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want it to contain %q", err, tc.want)
			}
		})
	}
}

func TestParseKeepsTheContextLineNearestEachRun(t *testing.T) {
	testcases := []struct {
		name      string
		hunk      []string
		oldStart  int
		newStart  int
		wantLines []patch.Line
	}{
		{
			name:     "three lines of context are reduced to one on each side",
			hunk:     []string{"@@ -3,7 +3,7 @@", " a", " b", " c", "-x", "+y", " d", " e", " f"},
			oldStart: 5, newStart: 5,
			wantLines: []patch.Line{
				{Start: true, Num: 6, Text: "x", Before: &patch.Context{Old: 5, New: 5, Text: "c"}},
				{Added: true, Num: 6, Text: "y", After: &patch.Context{Old: 7, New: 7, Text: "d"}},
			},
		},
		{
			name:     "the line between two runs is the same context for both",
			hunk:     []string{"@@ -1,5 +1,5 @@", " a", "-b", "+B", " c", "-d", "+D", " e"},
			oldStart: 1, newStart: 1,
			wantLines: []patch.Line{
				{Start: true, Num: 2, Text: "b", Before: &patch.Context{Old: 1, New: 1, Text: "a"}},
				{Added: true, Num: 2, Text: "B", After: &patch.Context{Old: 3, New: 3, Text: "c"}},
				{Start: true, Num: 4, Text: "d", Before: &patch.Context{Old: 3, New: 3, Text: "c"}},
				{Added: true, Num: 4, Text: "D", After: &patch.Context{Old: 5, New: 5, Text: "e"}},
			},
		},
		{
			name:     "a blank context line may have lost its space",
			hunk:     []string{"@@ -1,2 +1,2 @@", "", "-b", "+B"},
			oldStart: 1, newStart: 1,
			wantLines: []patch.Line{
				{Start: true, Num: 2, Text: "b", Before: &patch.Context{Old: 1, New: 1}},
				{Added: true, Num: 2, Text: "B"},
			},
		},
		{
			name:     "context lines count in the new numbers after a removal",
			hunk:     []string{"@@ -4,3 +4,2 @@", " a", "-b", " c"},
			oldStart: 4, newStart: 4,
			wantLines: []patch.Line{
				{Start: true, Num: 5, Text: "b", Before: &patch.Context{Old: 4, New: 4, Text: "a"}, After: &patch.Context{Old: 6, New: 5, Text: "c"}},
			},
		},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			files, err := patch.Parse(lines(append([]string{"diff --git a/f b/f", "--- a/f", "+++ b/f"}, tc.hunk...)...))
			if err != nil {
				t.Fatal(err)
			}
			h := files[0].Hunks[0]
			if h.OldStart != tc.oldStart || h.NewStart != tc.newStart {
				t.Errorf("hunk starts at %d,%d, want %d,%d", h.OldStart, h.NewStart, tc.oldStart, tc.newStart)
			}
			if !reflect.DeepEqual(h.Lines, tc.wantLines) {
				t.Errorf("got  %+v\nwant %+v", h.Lines, tc.wantLines)
			}
		})
	}
}

func TestParseRejectsPatchesOverTheLineCap(t *testing.T) {
	header := "diff --git a/f b/f\n--- a/f\n+++ b/f\n"
	testcases := []struct {
		name string
		body func(n int) string
	}{
		{"added lines", func(n int) string { return fmt.Sprintf("@@ -0,0 +1,%d @@\n", n) + strings.Repeat("+\n", n) }},
		{"context lines", func(n int) string { return fmt.Sprintf("@@ -1,%d +1,%d @@\n", n, n) + strings.Repeat(" \n", n) }},
		{"lines over several hunks", func(n int) string {
			return strings.Repeat("@@ -1 +1 @@\n-\n+\n", (n+1)/2)
		}},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := patch.Parse(header + tc.body(patch.MaxLines)); err != nil {
				t.Fatalf("a patch at the cap failed: %v", err)
			}
			_, err := patch.Parse(header + tc.body(patch.MaxLines+1))
			if err == nil || !strings.Contains(err.Error(), "patch is over") {
				t.Errorf("error = %v", err)
			}
		})
	}
}
