package app_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
)

// commitPair makes a repository with the base files committed, then the head
// files on top, after moving the paths in moves.
func commitPair(t testing.TB, base, head, moves map[string]string, removed []string) *repo {
	r := newRepo(t, "main")
	for p, c := range base {
		r.write(p, c)
	}
	r.commit("base")
	for from, to := range moves {
		r.git("mv", from, to)
	}
	for _, p := range removed {
		r.git("rm", "-q", p)
	}
	for p, c := range head {
		r.write(p, c)
	}
	r.commit("head")
	return r
}

// body drops the header and the skipped line of an output.
func body(out string) string {
	lines := strings.SplitN(out, "\n", 3)
	return lines[2]
}

// facts is the part of a summary that the symbols and the API make.
func facts(out string) string {
	start, end := strings.Index(out, "symbols:"), strings.Index(out, "complexity:")
	if start < 0 || end < 0 {
		return out
	}
	return out[start:end]
}

const goBase = `package a

func Keep() int { return 1 }

func Gone() {}

func Edit(x int) int {
	return x
}

func Sig(a int) {}

func hidden(a int) {}

type Store struct{}

func (s *Store) Get(id string) string {
	return id
}
`

const goHead = `package a

func Keep() int { return 1 }

func Edit(x int) int {
	return x + 1
}

func Sig(a int, b int) {}

func hidden(a, b int) {}

func Add() {}

type Store struct{}

func (s *Store) Get(id string) string {
	return id + "!"
}

func (s *Store) Put(id string) {}
`

const pyBase = `class Outer:
    limit = 1

    def method(self, a):
        def inner(b):
            return b + 1
        return inner(a)


def top(x, y=2):
    return x


def _hidden(x):
    return x
`

const pyHead = `class Outer:
    limit = 1

    def method(self, a):
        def inner(b):
            return b + 2
        return inner(a)


def top(x, y=3):
    return x


def _hidden(x, z):
    return x
`

const tsBase = `export class Svc {
  run(a: string): string {
    return a;
  }
}

export function build(a: number): number {
  return a;
}

function local(a: number) {
  return a;
}
`

const tsHead = `export class Svc {
  run(a: string, b: string): string {
    return a;
  }
}

export function build(a: number, b: number): number {
  return a;
}

function local(a: number, b: number) {
  return a;
}
`

const javaBase = `public class J {
    public void put(int a) {
        System.out.println(a);
    }

    public void put(String a) {
        System.out.println(a);
    }
}
`

const javaHead = `public class J {
    public void put(int a) {
        System.out.println(a);
    }

    public void put(String a) {
        System.out.println(a + 1);
    }
}
`

// goBroken ends in a function that does not parse.
const goBroken = `package a

func Good() int {
	return 1
}

func Last() int {
	return 3
}

func Bad( {
`

func longLine(body string) string {
	return "package a\n\n// " + strings.Repeat("x", 5000) + "\n\nfunc F() {" + body + "}\n"
}

func TestSymbolsOfRange(t *testing.T) {
	testcases := []struct {
		name    string
		base    map[string]string
		head    map[string]string
		moves   map[string]string
		removed []string
	}{
		{name: "go functions and methods", base: map[string]string{"a.go": goBase}, head: map[string]string{"a.go": goHead}},
		{name: "python nested function and unexported change", base: map[string]string{"m.py": pyBase}, head: map[string]string{"m.py": pyHead}},
		{name: "typescript signature change", base: map[string]string{"t.ts": tsBase}, head: map[string]string{"t.ts": tsHead}},
		{name: "java overloads match in order", base: map[string]string{"J.java": javaBase}, head: map[string]string{"J.java": javaHead}},
		{
			name:  "a renamed file keeps its symbols",
			base:  map[string]string{"old.go": "package a\n\nfunc One() int {\n\treturn 1\n}\n\nfunc Two() int {\n\treturn 2\n}\n"},
			head:  map[string]string{"new.go": "package a\n\nfunc One() int {\n\treturn 1\n}\n\nfunc Two() int {\n\treturn 22\n}\n"},
			moves: map[string]string{"old.go": "new.go"},
		},
		{
			name:    "added and deleted files",
			base:    map[string]string{"gone.go": "package a\n\nfunc Gone() {}\n\nfunc Also() {}\n"},
			head:    map[string]string{"new.go": "package a\n\nfunc New() {}\n"},
			removed: []string{"gone.go"},
		},
		{name: "a file without grammar stays hunks", base: map[string]string{"notes.txt": "a\n"}, head: map[string]string{"notes.txt": "b\n"}},
		{name: "a syntax error keeps the symbols outside it", base: map[string]string{"a.go": goBroken}, head: map[string]string{"a.go": strings.Replace(goBroken, "return 1", "return 11", 1)}},
		{name: "a file with a very long line stays hunks", base: map[string]string{"a.go": longLine("")}, head: map[string]string{"a.go": longLine(" return ")}},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			r := commitPair(t, tc.base, tc.head, tc.moves, tc.removed)
			slug := strings.ReplaceAll(tc.name, " ", "-")
			diff := body(r.run(t, "diff", "HEAD~1..HEAD").stdout)
			summary := facts(r.run(t, "summary", "HEAD~1..HEAD").stdout)
			for name, got := range map[string]string{slug + ".diff.txt": diff, slug + ".summary.txt": summary} {
				if want := testdata(t, "symbols/"+name); got != want {
					t.Errorf("%s:\n%s\nwant:\n%s", name, got, want)
				}
			}
		})
	}
}

func TestSymbolsJSON(t *testing.T) {
	r := commitPair(t, map[string]string{"a.go": goBase, "notes.txt": "a\n"}, map[string]string{"a.go": goHead, "notes.txt": "b\n"}, nil, nil)
	type symbol struct {
		Status, Kind, Name, Container, Signature string
		Exported                                 bool
		Lines                                    struct{ Start, End int }
		Changes                                  []struct {
			Kind string
			Line int
		}
	}
	var diff struct {
		Results struct {
			Files []struct {
				Path    string
				Parsed  bool
				Symbols []symbol
				Hunks   []struct{ Lines []struct{ Text string } }
			}
		}
	}
	if err := json.Unmarshal([]byte(r.run(t, "diff", "--json", "HEAD~1..HEAD").stdout), &diff); err != nil {
		t.Fatal(err)
	}
	files := diff.Results.Files
	if len(files) != 2 || !files[0].Parsed || files[1].Parsed {
		t.Fatalf("files %+v, want a.go parsed and notes.txt not", files)
	}
	var got []string
	for _, s := range files[0].Symbols {
		got = append(got, strings.Join([]string{s.Status, s.Kind, s.Container, s.Name, s.Signature}, "|"))
	}
	want := []string{
		"removed|function||Gone|()",
		"modified|function||Edit|(x int) int",
		"modified|function||Sig|(a int, b int)",
		"modified|function||hidden|(a, b int)",
		"added|function||Add|()",
		"modified|method|Store|Get|(id string) string",
		"added|method|Store|Put|(id string)",
	}
	if !slices.Equal(got, want) {
		t.Errorf("symbols\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if gone := files[0].Symbols[0]; gone.Lines.Start != 5 || gone.Lines.End != 5 || len(gone.Changes) != 0 {
		t.Errorf("a removed symbol has lines %+v and %d changes, want its range and none", gone.Lines, len(gone.Changes))
	}
	if len(files[1].Symbols) != 0 || len(files[1].Hunks) != 1 {
		t.Errorf("notes.txt has %d symbols and %d hunks, want plain hunks", len(files[1].Symbols), len(files[1].Hunks))
	}

	var summary struct {
		Results struct {
			Symbols struct {
				Added, Removed, Modified, Unparsed int
				Kinds                              map[string]int
				Changed                            []struct{ Path, Name string }
			}
			API []struct {
				Status, Name, OldSignature string
			}
			Unavailable []string
		}
	}
	if err := json.Unmarshal([]byte(r.run(t, "summary", "--json", "HEAD~1..HEAD").stdout), &summary); err != nil {
		t.Fatal(err)
	}
	s := summary.Results
	if s.Symbols.Added != 2 || s.Symbols.Removed != 1 || s.Symbols.Modified != 4 || s.Symbols.Unparsed != 1 || s.Symbols.Kinds["method"] != 2 || len(s.Symbols.Changed) != 7 {
		t.Errorf("symbols %+v", s.Symbols)
	}
	if len(s.API) != 4 || s.API[1].Name != "Sig" || s.API[1].Status != "changed" || s.API[1].OldSignature != "(a int)" {
		t.Errorf("api %+v", s.API)
	}
	if !slices.Equal(s.Unavailable, []string{"complexity"}) {
		t.Errorf("unavailable %v, want complexity", s.Unavailable)
	}
}

func TestSymbolOutputIsDeterministic(t *testing.T) {
	base, head := map[string]string{}, map[string]string{}
	for i := range 24 {
		name := fmt.Sprintf("p%02d/f.go", i)
		base[name], head[name] = goBase, goHead
	}
	r := commitPair(t, base, head, nil, nil)
	for _, args := range [][]string{{"diff", "HEAD~1..HEAD"}, {"summary", "HEAD~1..HEAD"}, {"diff", "--json", "HEAD~1..HEAD"}, {"summary", "--json", "HEAD~1..HEAD"}} {
		first, second := r.run(t, args...), r.run(t, args...)
		if first.code != 0 || first != second {
			t.Errorf("%v: two runs differ or fail (code %d)", args, first.code)
		}
	}
	diff := r.run(t, "diff", "HEAD~1..HEAD").stdout
	var order []string
	for _, line := range strings.Split(diff, "\n") {
		if strings.HasSuffix(line, "(modified)") {
			order = append(order, line)
		}
	}
	if !slices.IsSorted(order) || len(order) != 24 {
		t.Errorf("files are not in path order: %v", order)
	}
}
