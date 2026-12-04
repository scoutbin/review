package app_test

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

var (
	hunkLine = regexp.MustCompile(`^@@(?: -(\d+)(?:,(\d+))?)?(?: \+(\d+)(?:,(\d+))?)? @@`)
	fileLine = regexp.MustCompile(`^(?:\S+ -> )?(\S+) \((?:modified|added|renamed)`)
)

// checkHunks walks the hunks of a text diff and reports every line whose text
// is not the text of the base or head file at the number the hunk line implies,
// every hunk with a count its header does not state, and every changed line numbered
// twice in a file. A renamed file is read from the path in moves.
func checkHunks(t testing.TB, out string, base, head, moves map[string]string) {
	t.Helper()
	atoi := func(s string, empty int) int {
		if s == "" {
			return empty
		}
		n, _ := strconv.Atoi(s)
		return n
	}
	var oldLines, newLines []string
	var file string
	var oldNum, newNum, oldLeft, newLeft int
	seen := map[string]bool{}
	mark := func(side string, n int, line string) {
		key := fmt.Sprint(file, side, n)
		if seen[key] {
			t.Errorf("%s: %s line %d is listed twice: %q", file, side, n, line)
		}
		seen[key] = true
	}
	check := func(side string, lines []string, n int, line string) {
		have := "(no such line)"
		if n >= 1 && n <= len(lines) {
			have = lines[n-1]
		}
		if have != line[1:] {
			t.Errorf("%s: %s line %d is %q, the hunk shows %q", file, side, n, have, line[1:])
		}
	}
	split := func(s string) []string { return strings.Split(strings.TrimSuffix(s, "\n"), "\n") }
	for _, line := range strings.Split(out, "\n") {
		if m := hunkLine.FindStringSubmatch(line); m != nil {
			if oldLeft != 0 || newLeft != 0 {
				t.Errorf("%s: a hunk ends %d old and %d new lines short", file, oldLeft, newLeft)
			}
			oldNum, oldLeft, newNum, newLeft = atoi(m[1], 0), atoi(m[2], 1), atoi(m[3], 0), atoi(m[4], 1)
			if m[1] == "" {
				oldLeft = 0
			}
			if m[3] == "" {
				newLeft = 0
			}
			continue
		}
		if line == "" || strings.HasPrefix(line, `\`) {
			continue
		}
		if m := fileLine.FindStringSubmatch(line); m != nil {
			file = m[1]
			oldPath := file
			for from, to := range moves {
				if to == file {
					oldPath = from
				}
			}
			oldLines, newLines = split(base[oldPath]), split(head[file])
			continue
		}
		switch line[0] {
		case '-':
			check("old", oldLines, oldNum, line)
			mark("old", oldNum, line)
			oldNum, oldLeft = oldNum+1, oldLeft-1
		case '+':
			check("new", newLines, newNum, line)
			mark("new", newNum, line)
			newNum, newLeft = newNum+1, newLeft-1
		case ' ':
			check("old", oldLines, oldNum, line)
			check("new", newLines, newNum, line)
			oldNum, oldLeft, newNum, newLeft = oldNum+1, oldLeft-1, newNum+1, newLeft-1
		}
	}
	if oldLeft != 0 || newLeft != 0 {
		t.Errorf("%s: the last hunk ends %d old and %d new lines short", file, oldLeft, newLeft)
	}
}

func lines(s ...string) string { return strings.Join(s, "\n") + "\n" }

func TestHunkHeadersFollowTheLinesShown(t *testing.T) {
	testcases := []struct {
		name       string
		base, head string
	}{
		{
			name: "a symbol whose changed lines are separated by those of another",
			base: lines("package a", "", "func F(a, b int) int {", "\treturn cmp.Or(", "\t\tx(a),", "\t\ty(b),", "\t)", "}"),
			head: lines("package a", "", "// N orders.", "func N(a, b int) int {", "\treturn cmp.Or(", "\t\tx(a),", "\t\ty(b),", "\t)", "}", "", "func F(a, b int) int {", "\treturn cmp.Or(", "\t\tN(a, b),", "\t)", "}"),
		},
		{
			name: "a doc comment from a run apart from its function",
			base: lines("package a", "", "// F does x.", "func F() int {", "\treturn 1", "}", "", "func G() int {", "\treturn 1", "}"),
			head: lines("package a", "", "func N() int {", "\treturn 0", "}", "", "// F does y.", "// Really.", "func F() int {", "\treturn 1", "}", "", "func G() int {", "\treturn 1", "}"),
		},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			r := commitPair(t, map[string]string{"a.go": tc.base}, map[string]string{"a.go": tc.head}, nil, nil)
			out := r.run(t, "diff", "HEAD~1..HEAD").stdout
			checkHunks(t, out, map[string]string{"a.go": tc.base}, map[string]string{"a.go": tc.head}, nil)
		})
	}
}
