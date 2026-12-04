package app_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// numbered is the text of lines "1" to "9", with the lines in edits replaced.
func numbered(edits map[int]string) string {
	var b strings.Builder
	for i := 1; i <= 9; i++ {
		if e, ok := edits[i]; ok {
			b.WriteString(e)
		} else {
			fmt.Fprint(&b, i)
		}
		b.WriteByte('\n')
	}
	return b.String()
}

// fromFile is the output of a file, from its status line on.
func fromFile(out, name string) string {
	return out[strings.Index(out, name+" (modified)\n"):]
}

func TestDiffShowsOneContextLine(t *testing.T) {
	testcases := []struct {
		name         string
		base, head   string
		want         string
		wantJSON     string
		added, minus int
	}{
		{
			name: "one changed line has context on both sides",
			base: numbered(nil), head: numbered(map[int]string{5: "five"}),
			want:     "@@ -4,3 +4,3 @@\n 4\n-5\n+five\n 6\n",
			wantJSON: "c4 -5 +5 c6", added: 1, minus: 1,
		},
		{
			name: "runs one line apart share the line between them",
			base: numbered(nil), head: numbered(map[int]string{3: "three", 5: "five"}),
			want:     "@@ -2,5 +2,5 @@\n 2\n-3\n+three\n 4\n-5\n+five\n 6\n",
			wantJSON: "c2 -3 +3 c4 -5 +5 c6", added: 2, minus: 2,
		},
		{
			name: "runs two lines apart join and show both lines between them",
			base: numbered(nil), head: numbered(map[int]string{3: "three", 6: "six"}),
			want:     "@@ -2,6 +2,6 @@\n 2\n-3\n+three\n 4\n 5\n-6\n+six\n 7\n",
			wantJSON: "c2 -3 +3 c4 c5 -6 +6 c7", added: 2, minus: 2,
		},
		{
			name: "runs three lines apart stay two hunks",
			base: numbered(nil), head: numbered(map[int]string{3: "three", 7: "seven"}),
			want:     "@@ -2,3 +2,3 @@\n 2\n-3\n+three\n 4\n@@ -6,3 +6,3 @@\n 6\n-7\n+seven\n 8\n",
			wantJSON: "c2 -3 +3 c4 c6 -7 +7 c8", added: 2, minus: 2,
		},
		{
			name: "a change on the first line has no context above",
			base: numbered(nil), head: numbered(map[int]string{1: "one"}),
			want:     "@@ -1,2 +1,2 @@\n-1\n+one\n 2\n",
			wantJSON: "-1 +1 c2", added: 1, minus: 1,
		},
		{
			name: "a change on the last line has no context below",
			base: numbered(nil), head: numbered(map[int]string{9: "nine"}),
			want:     "@@ -8,2 +8,2 @@\n 8\n-9\n+nine\n",
			wantJSON: "c8 -9 +9", added: 1, minus: 1,
		},
		{
			name: "an insertion counts only the added line",
			base: numbered(nil), head: strings.Replace(numbered(nil), "5\n", "5\nx\n", 1),
			want:     "@@ -5,2 +5,3 @@\n 5\n+x\n 6\n",
			wantJSON: "c5 +6 c7", added: 1,
		},
		{
			name: "a context line at the end of a file without a newline shows the marker",
			base: "1\n2", head: "one\n2",
			want:     "@@ -1,2 +1,2 @@\n-1\n+one\n 2\n\\ No newline at end of file\n",
			wantJSON: "-1 +1 c2", added: 1, minus: 1,
		},
	}
	type doc struct {
		Results struct {
			Files []struct {
				Added, Removed int
				Hunks          []struct {
					Lines []struct {
						Kind    string
						Line    int
						Context bool
					}
				}
			}
		}
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			r := commitPair(t, map[string]string{"f.txt": tc.base}, map[string]string{"f.txt": tc.head}, nil, nil)
			patch := r.git("diff", "-U3", "HEAD~1", "HEAD") + "\n"
			outputs := map[string]func(args ...string) result{
				"range": func(args ...string) result { return r.run(t, append(args, "HEAD~1..HEAD")...) },
				"patch": func(args ...string) result { return run(t, patch, args...) },
			}
			for name, do := range outputs {
				if got := fromFile(do("diff").stdout, "f.txt"); got != "f.txt (modified)\n"+tc.want {
					t.Errorf("%s diff:\n%s\nwant:\n%s", name, got, tc.want)
				}
				var d doc
				if err := json.Unmarshal([]byte(do("diff", "--json").stdout), &d); err != nil {
					t.Fatal(err)
				}
				var got []string
				for _, h := range d.Results.Files[0].Hunks {
					for _, l := range h.Lines {
						switch {
						case l.Context:
							got = append(got, fmt.Sprintf("c%d", l.Line))
						case l.Kind == "added":
							got = append(got, fmt.Sprintf("+%d", l.Line))
						default:
							got = append(got, fmt.Sprintf("-%d", l.Line))
						}
					}
				}
				if joined := strings.Join(got, " "); joined != tc.wantJSON {
					t.Errorf("%s json lines %q, want %q", name, joined, tc.wantJSON)
				}
				if err := json.Unmarshal([]byte(do("summary", "--json").stdout), &d); err != nil {
					t.Fatal(err)
				}
				if f := d.Results.Files[0]; f.Added != tc.added || f.Removed != tc.minus {
					t.Errorf("%s summary +%d -%d, want +%d -%d", name, f.Added, f.Removed, tc.added, tc.minus)
				}
				if sum, want := do("summary").stdout, fmt.Sprintf("f.txt  %d line", tc.added+tc.minus); !strings.Contains(sum, want) {
					t.Errorf("%s summary lacks %q:\n%s", name, want, sum)
				}
			}
		})
	}
}

func TestContextInANeighbouringSymbolDoesNotMoveTheChange(t *testing.T) {
	const base = "package a\n\nfunc A() int {\n\treturn 1\n}\nfunc B() int {\n\treturn 2\n}\n"
	head := strings.Replace(base, "func B() int", "func B(x int) int", 1)
	r := commitPair(t, map[string]string{"a.go": base}, map[string]string{"a.go": head}, nil, nil)
	out := r.run(t, "diff", "HEAD~1..HEAD").stdout
	want := "a.go (modified)\nmodified function B(x int) int\n@@ -5,3 +5,3 @@\n }\n-func B() int {\n+func B(x int) int {\n \treturn 2\n"
	if !strings.HasSuffix(out, want) {
		t.Errorf("diff:\n%s\nwant to end with:\n%s", out, want)
	}
	if strings.Contains(out, "function A()") {
		t.Errorf("the neighbour with the context line is listed as changed:\n%s", out)
	}
	sum := r.run(t, "summary", "--all", "HEAD~1..HEAD").stdout
	if strings.Contains(sum, "function A") {
		t.Errorf("summary lists the neighbour as changed:\n%s", sum)
	}
}

func TestContextThatRepeatsAGeneratedMarkerDoesNotMakeAFileGenerated(t *testing.T) {
	const base = "// Code generated by protoc. DO NOT EDIT.\npackage a\n\nfunc F() int { return 1 }\n"
	head := strings.Replace(base, "package a", "package b", 1)
	r := commitPair(t, map[string]string{"gen.go": base}, map[string]string{"gen.go": head}, nil, nil)
	patch := r.git("diff", "-U3", "HEAD~1", "HEAD") + "\n"
	for name, out := range map[string]string{
		"range": r.run(t, "diff", "HEAD~1..HEAD").stdout,
		"patch": run(t, patch, "diff").stdout,
	} {
		if !strings.Contains(out, "gen.go (modified)\n@@ -1,3 +1,3 @@\n // Code generated by protoc. DO NOT EDIT.\n-package a\n+package b\n \n") {
			t.Errorf("%s: the file is not shown as modified:\n%s", name, out)
		}
		if strings.Contains(out, "generated,") || strings.Contains(out, "skipped: 1") {
			t.Errorf("%s: the file is skipped as generated:\n%s", name, out)
		}
	}
}
