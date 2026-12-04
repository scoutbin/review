package app_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// ifs is a Go function with n sequential ifs: cyclomatic n+1, nesting 1.
func ifs(name string, n int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "func %s(a int) int {\n", name)
	for i := range n {
		fmt.Fprintf(&b, "\tif a == %d {\n\t\ta++\n\t}\n", i)
	}
	return b.String() + "\treturn a\n}\n\n"
}

// nested is a Go function with d nested ifs: cyclomatic d+1, nesting d.
func nested(name string, d int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "func %s(a int) int {\n", name)
	for i := range d {
		fmt.Fprintf(&b, "%sif a == %d {\n", strings.Repeat("\t", i+1), i)
	}
	b.WriteString(strings.Repeat("\t", d+1) + "a++\n")
	for i := d - 1; i >= 0; i-- {
		b.WriteString(strings.Repeat("\t", i+1) + "}\n")
	}
	return b.String() + "\treturn a\n}\n\n"
}

const goHeader = "package a\n\n"

func TestComplexityCrossingsInTheBrief(t *testing.T) {
	testcases := []struct {
		name       string
		base, head string
		want       string
		line       string
	}{
		{"up over warn", ifs("F", 7), ifs("F", 13), "function F  cyclomatic 8 -> 14, crossed warn (10)", "complexity: 1 function changed, cyclomatic +6 -0, max nesting 1"},
		{"down below warn", ifs("F", 13), ifs("F", 7), "function F  cyclomatic 14 -> 8, below warn (10)", "complexity: 1 function changed, cyclomatic +0 -6, max nesting 1"},
		{"up over max", ifs("F", 18), ifs("F", 21), "function F  cyclomatic 19 -> 22, crossed max (20)", "complexity: 1 function changed, cyclomatic +3 -0, max nesting 1"},
		{"down below max", ifs("F", 21), ifs("F", 15), "function F  cyclomatic 22 -> 16, below max (20)", "complexity: 1 function changed, cyclomatic +0 -6, max nesting 1"},
		{"max straight down to below warn", ifs("F", 21), ifs("F", 2), "function F  cyclomatic 22 -> 3, below warn (10)", ""},
		{"nesting up over warn", nested("F", 3), nested("F", 4), "function F  nesting 3 -> 4, crossed warn (4)", "complexity: 1 function changed, cyclomatic +1 -0, max nesting 4"},
		{"both modes in one fact", nested("F", 3), nested("F", 11), "function F  cyclomatic 4 -> 12, crossed warn (10); nesting 3 -> 11, crossed max (6)", ""},
		{"an added function at warn", "", ifs("F", 9), "function F  cyclomatic 10, added, at or over warn (10)", "complexity: 1 function changed, cyclomatic +10 -0, max nesting 1"},
		{"growth inside a level over warn", ifs("F", 11), ifs("F", 12), "function F  cyclomatic 12 -> 13, over warn (10)", "complexity: 1 function changed, cyclomatic +1 -0, max nesting 1"},
		{"growth inside a level below warn", ifs("F", 3), ifs("F", 5), "", "complexity: 1 function changed, cyclomatic +2 -0, max nesting 1"},
		{"growth inside max", ifs("F", 21), ifs("F", 29), "function F  cyclomatic 22 -> 30, over max (20)", "complexity: 1 function changed, cyclomatic +8 -0, max nesting 1"},
		{"a drop inside a level", ifs("F", 29), ifs("F", 24), "", "complexity: 1 function changed, cyclomatic +0 -5, max nesting 1"},
		{"an added function below warn", "", ifs("F", 8), "", "complexity: 1 function changed, cyclomatic +9 -0, max nesting 1"},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			r := commitPair(t, map[string]string{"a.go": goHeader + "func Keep() int { return 1 }\n\n" + tc.base},
				map[string]string{"a.go": goHeader + "func Keep() int { return 1 }\n\n" + tc.head}, nil, nil)
			out := r.run(t, "summary", "HEAD~1..HEAD").stdout
			lookAt := out[strings.Index(out, "look at:"):strings.Index(out, "\napi:")]
			if tc.want == "" && strings.Contains(lookAt, "cyclomatic") || tc.want != "" && !strings.Contains(lookAt, tc.want) {
				t.Errorf("look at lacks %q:\n%s", tc.want, out)
			}
			if tc.line != "" && !strings.Contains(out, "\n"+tc.line+"\n") {
				t.Errorf("lacks %q:\n%s", tc.line, out)
			}
		})
	}
}

func TestUnchangedFunctionsLeaveTheComplexityOutput(t *testing.T) {
	base := goHeader + ifs("Heavy", 25) + ifs("Edited", 2)
	head := goHeader + ifs("Heavy", 25) + strings.Replace(ifs("Edited", 2), "a++", "a += 2", 1)
	r := commitPair(t, map[string]string{"a.go": base}, map[string]string{"a.go": head}, nil, nil)
	for _, args := range [][]string{{"summary", "--all"}, {"summary", "--json"}, {"diff"}} {
		out := r.run(t, append(args, "HEAD~1..HEAD")...).stdout
		if strings.Contains(out, "Heavy") {
			t.Errorf("%v names the unchanged function:\n%s", args, out)
		}
	}
	all := r.run(t, "summary", "--all", "HEAD~1..HEAD").stdout
	if want := "modified function a.go:82 Edited(a int) int  cyclomatic 3 -> 3, nesting 1 -> 1\n"; !strings.Contains(all, want) {
		t.Errorf("lacks %q:\n%s", want, all)
	}
	if strings.Contains(r.run(t, "diff", "HEAD~1..HEAD").stdout, "cyclomatic") {
		t.Error("diff shows a cyclomatic value that did not change")
	}
	if line := "complexity: 1 function changed, cyclomatic +0 -0, max nesting 1\n"; !strings.Contains(r.run(t, "summary", "HEAD~1..HEAD").stdout, line) {
		t.Errorf("lacks %q", line)
	}
}

func TestDiffHeaderShowsAChangedCyclomatic(t *testing.T) {
	r := commitPair(t, map[string]string{"a.go": goHeader + ifs("F", 2) + ifs("Gone", 3)},
		map[string]string{"a.go": goHeader + ifs("F", 4) + ifs("New", 5) + ifs("Plain", 0)}, nil, nil)
	out := r.run(t, "diff", "HEAD~1..HEAD").stdout
	for _, want := range []string{"modified function F(a int) int  cyclomatic 3 -> 5\n", "added function New(a int) int  cyclomatic 6\n", "added function Plain(a int) int\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "removed function Gone(a int) int  cyclomatic") {
		t.Errorf("a removed function shows a cyclomatic value:\n%s", out)
	}
}

func TestUnmeasuredFunctionsAreNeverZero(t *testing.T) {
	broken := func(v string) string {
		return goHeader + "func Bad() int {\n\tif x := ; {\n\t}\n\treturn " + v + "\n}\n\n" + ifs("Fine", 1)
	}
	r := commitPair(t, map[string]string{"a.go": broken("1")}, map[string]string{"a.go": broken("2")}, nil, nil)
	out := r.run(t, "summary", "--all", "HEAD~1..HEAD").stdout
	if !strings.Contains(out, "Bad() int  unmeasured\n") || !strings.Contains(out, "complexity: no functions changed, 1 unmeasured\n") {
		t.Errorf("text:\n%s", out)
	}
	var doc struct {
		Results struct {
			Complexity struct {
				Functions []map[string]any
			}
		}
	}
	if err := json.Unmarshal([]byte(r.run(t, "summary", "--json", "HEAD~1..HEAD").stdout), &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Results.Complexity.Functions) != 1 {
		t.Fatalf("functions %v", doc.Results.Complexity.Functions)
	}
	f := doc.Results.Complexity.Functions[0]
	if f["unmeasured"] != true || f["cyclomatic"] != nil || f["nesting"] != nil || f["name"] != "Bad" {
		t.Errorf("function %v", f)
	}
}

func TestComplexityJSON(t *testing.T) {
	r := commitPair(t, map[string]string{"a.go": goHeader + ifs("F", 3) + ifs("Gone", 1)},
		map[string]string{"a.go": goHeader + ifs("F", 12) + ifs("New", 2)}, nil, nil)
	var doc struct {
		Results struct {
			Unavailable []string
			Complexity  struct {
				Thresholds map[string]map[string]int
				Functions  []struct {
					Path, Status, Kind, Name string
					Line                     int
					Unmeasured               bool
					Cyclomatic, Nesting      map[string]int
				}
			}
		}
	}
	if err := json.Unmarshal([]byte(r.run(t, "summary", "--json", "HEAD~1..HEAD").stdout), &doc); err != nil {
		t.Fatal(err)
	}
	c := doc.Results.Complexity
	if c.Thresholds["cyclomatic"]["warn"] != 10 || c.Thresholds["cyclomatic"]["max"] != 20 || c.Thresholds["nesting"]["warn"] != 4 || c.Thresholds["nesting"]["max"] != 6 {
		t.Errorf("thresholds %v", c.Thresholds)
	}
	type row struct {
		status, name string
		cyc          map[string]int
	}
	var got []row
	for _, f := range c.Functions {
		got = append(got, row{f.Status, f.Name, f.Cyclomatic})
	}
	want := []row{{"modified", "F", map[string]int{"before": 4, "after": 13}}, {"added", "New", map[string]int{"after": 3}}, {"removed", "Gone", map[string]int{"before": 2}}}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("functions %v, want %v", got, want)
	}
	if len(doc.Results.Unavailable) != 0 {
		t.Errorf("unavailable %v", doc.Results.Unavailable)
	}
}

func TestComplexityOutputIsDeterministic(t *testing.T) {
	r := commitPair(t, map[string]string{"a.go": goHeader + ifs("A", 3) + ifs("B", 12), "b.go": goHeader + ifs("C", 5)},
		map[string]string{"a.go": goHeader + ifs("A", 13) + ifs("B", 2), "b.go": goHeader + ifs("C", 25)}, nil, nil)
	for _, args := range [][]string{{"summary", "--all"}, {"summary", "--json"}, {"diff"}} {
		first := r.run(t, append(args, "HEAD~1..HEAD")...)
		for range 3 {
			if again := r.run(t, append(args, "HEAD~1..HEAD")...); again != first {
				t.Fatalf("%v differs between runs", args)
			}
		}
	}
}

func TestDiffRunsKeepTheirOwnHeaders(t *testing.T) {
	fn := func(body ...string) string {
		return "package a\n\nfunc F(a int) int {\n\t" + strings.Join(body, "\n\t") + "\n\treturn a\n}\n"
	}
	base := fn("a = 1", "a = 2", "a = 3", "a = 4", "a = 5", "a = 6")
	testcases := []struct {
		name string
		head string
		want string
	}{
		{"a removal and a distant addition stay two runs", fn("a = 1", "a = 3", "a = 4", "a = 5", "a = 6", "a = 7"),
			"modified function F(a int) int\n@@ -4,3 +4,2 @@\n \ta = 1\n-\ta = 2\n \ta = 3\n@@ -9,2 +8,3 @@\n \ta = 6\n+\ta = 7\n \treturn a\n"},
		{"a replacement is one run", fn("a = 1", "a = 2", "b = 3", "a = 4", "a = 5", "a = 6"),
			"@@ -5,3 +5,3 @@\n \ta = 2\n-\ta = 3\n+\tb = 3\n \ta = 4\n"},
		{"a longer replacement counts both sides", fn("a = 1", "a = 2", "b = 3", "b = 4", "b = 5", "a = 6"),
			"@@ -5,5 +5,5 @@\n \ta = 2\n-\ta = 3\n-\ta = 4\n-\ta = 5\n+\tb = 3\n+\tb = 4\n+\tb = 5\n \ta = 6\n"},
		{"added lines count", fn("a = 1", "a = 2", "a = 3", "a = 4", "a = 5", "a = 6", "a = 7", "a = 8"),
			"@@ -9,2 +9,4 @@\n \ta = 6\n+\ta = 7\n+\ta = 8\n \treturn a\n"},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			r := commitPair(t, map[string]string{"a.go": base}, map[string]string{"a.go": tc.head}, nil, nil)
			out := r.run(t, "diff", "HEAD~1..HEAD").stdout
			if !strings.Contains(out, tc.want) {
				t.Errorf("lacks %q:\n%s", tc.want, out)
			}
		})
	}
}
