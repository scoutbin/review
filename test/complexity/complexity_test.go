package complexity_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/scoutbin/review/internal/complexity"
	"github.com/scoutbin/syntax/engine"
	"github.com/scoutbin/syntax/lang"
	"github.com/scoutbin/syntax/symbols"
)

var eng *engine.Engine

func TestMain(m *testing.M) {
	ctx := context.Background()
	dir, err := os.MkdirTemp("", "review-complexity")
	if err != nil {
		panic(err)
	}
	eng = engine.New(ctx, dir)
	code := m.Run()
	eng.Close(ctx)
	os.RemoveAll(dir)
	os.Exit(code)
}

// parsed is a fixture with its language, symbols and nodes.
type parsed struct {
	lang  lang.Language
	src   []byte
	file  symbols.File
	nodes []engine.Node
}

func parse(t testing.TB, name string) parsed {
	t.Helper()
	src, err := os.ReadFile(filepath.Join("..", "testdata", "complexity", name))
	if err != nil {
		t.Fatal(err)
	}
	l, ok := lang.Detect(name, src)
	if !ok {
		t.Fatalf("no language for %s", name)
	}
	file, err := eng.Extract(context.Background(), l, src)
	if err != nil {
		t.Fatal(err)
	}
	nodes, err := eng.Nodes(context.Background(), l, src)
	if err != nil {
		t.Fatal(err)
	}
	return parsed{l, src, file, nodes}
}

// measures returns the result of each symbol by its qualified name.
func (p parsed) measures() map[string]complexity.Result {
	out := map[string]complexity.Result{}
	res := complexity.Of(p.lang.ID, p.src, p.nodes, p.file.Symbols)
	for i, s := range p.file.Symbols {
		name := s.Name
		if s.Container != "" {
			name = s.Container + "." + name
		}
		out[name] = res[i]
	}
	return out
}

var fixtures = map[string][]string{
	"go":         {"sample.go"},
	"typescript": {"sample.ts"},
	"javascript": {"sample.js"},
	"python":     {"sample.py"},
	"rust":       {"sample.rs"},
	"java":       {"Sample.java"},
	"csharp":     {"Sample.cs"},
	"bash":       {"sample.sh"},
}

func TestEveryKindOfATableOccursInItsFixtures(t *testing.T) {
	for id, files := range fixtures {
		t.Run(id, func(t *testing.T) {
			seen := map[string]bool{}
			for _, f := range files {
				for _, n := range parse(t, f).nodes {
					seen[n.Kind] = true
				}
			}
			for role, kinds := range complexity.Roles(id) {
				for _, k := range kinds {
					if !seen[k] {
						t.Errorf("%s kind %q does not occur in %v", role, k, files)
					}
				}
			}
		})
	}
}

// want is the complexity worked out by hand from the fixture of a function:
// the decisions it holds plus one, and the deepest nesting of its branches,
// loops and catches.
type want struct{ cyclomatic, nesting int }

func TestHandComputedValues(t *testing.T) {
	testcases := []struct {
		file string
		want map[string]want
	}{
		{"sample.go", map[string]want{
			"Plain":    {1, 0},
			"Branches": {8, 2}, // if, &&, else if, ||, range, if, for
			"Switches": {5, 0}, // 2 type cases, 1 expression case, 1 select case, defaults free
			"Closure":  {2, 1}, // the if inside the closure counts for the function
			"Deep":     {4, 3},
			"T.Method": {2, 1},
		}},
		{"sample.ts", map[string]want{
			"plain":    {1, 0},
			"branches": {12, 2}, // if, &&, else if, ||, for of, if, for in, for, while, do, ??
			"switches": {3, 0},
			"tries":    {3, 1},
			"arrow":    {2, 0}, // a ternary does not nest
			"deep":     {4, 3},
			"K.method": {2, 1},
			"wraps":    {2, 0}, // && inside a function expression
			"gen":      {2, 1},
		}},
		{"sample.js", map[string]want{
			"plain":    {1, 0},
			"branches": {12, 2},
			"switches": {3, 0},
			"tries":    {3, 1},
			"arrow":    {2, 0},
			"deep":     {4, 3},
			"K.method": {2, 1},
			"wraps":    {2, 0},
			"gen":      {2, 1},
		}},
		{"sample.py", map[string]want{
			"plain":          {1, 0},
			"branches":       {10, 2}, // if, and, elif, or, for, if, while, comprehension for and if; while else is free
			"tries":          {4, 1},
			"closures":       {2, 0}, // the lambda counts for closures, inner is its own function
			"closures.inner": {2, 1},
			"matches":        {3, 0},
			"deep":           {4, 3},
			"K.method":       {2, 1},
		}},
		{"sample.rs", map[string]want{
			"plain":    {1, 0},
			"branches": {10, 2},
			"matches":  {3, 0}, // 2 arms and the wildcard arm is free
			"closure":  {2, 1},
			"deep":     {4, 3},
			"T.method": {2, 1},
			"refs":     {1, 0}, // a dereference is no logical operator
		}},
		{"Sample.java", map[string]want{
			"Sample.plain":    {1, 0},
			"Sample.branches": {10, 2},
			"Sample.switches": {4, 0}, // case 1, 2 and 3 each count
			"Sample.arrows":   {3, 0},
			"Sample.tries":    {4, 1},
			"Sample.lambda":   {2, 1},
			"Sample.deep":     {4, 3},
			"Sample.Sample":   {2, 1},
			"Abs.none":        {1, 0},
		}},
		{"Sample.cs", map[string]want{
			"Sample.Plain":    {1, 0},
			"Sample.Branches": {10, 2},
			"Sample.Switches": {4, 0},
			"Sample.Arrows":   {4, 0}, // 2 arms, ?? and the discard arm is free
			"Sample.Tries":    {4, 1},
			"Sample.Closure":  {2, 1},
			"Closure.Local":   {2, 0}, // a local function is its own function
			"Sample.Deep":     {4, 3},
			"Sample.Sample":   {3, 1},
			"Sample.Delegate": {2, 0},
		}},
		{"sample.sh", map[string]want{
			"plain":    {1, 0},
			"branches": {11, 2}, // if, &&, elif, ||, for, if, c-style for, while, until, ternary
			"cases":    {3, 0},
			"deep":     {4, 3},
			"logic":    {3, 1}, // && inside [[ ]]
		}},
	}
	for _, tc := range testcases {
		t.Run(tc.file, func(t *testing.T) {
			got := parse(t, tc.file).measures()
			for name, w := range tc.want {
				r, ok := got[name]
				switch {
				case !ok:
					t.Errorf("%s: no symbol, have %v", name, got)
				case !r.OK:
					t.Errorf("%s: unmeasured", name)
				case r.Cyclomatic != w.cyclomatic || r.Nesting != w.nesting:
					t.Errorf("%s: cyclomatic %d nesting %d, want %d and %d", name, r.Cyclomatic, r.Nesting, w.cyclomatic, w.nesting)
				}
			}
		})
	}
}

func TestUnmeasuredIsNeverZero(t *testing.T) {
	goSrc := "package a\n\ntype T struct{}\n\nfunc Fine() int {\n\treturn 1\n}\n\nfunc Broken() int {\n\tif x := ; {\n\t}\n\treturn 1\n}\n"
	testcases := []struct {
		name     string
		language string
		file     string
		src      string
		measured []string
		not      []string
	}{
		{name: "a language without a table", language: "cobol", file: "a.go", src: goSrc, not: []string{"Fine", "Broken", "T"}},
		{name: "a function with a syntax error, a type and a sound function", language: "go", file: "a.go", src: goSrc, measured: []string{"Fine"}, not: []string{"Broken", "T"}},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			src := []byte(tc.src)
			l, _ := lang.Detect(tc.file, src)
			file, err := eng.Extract(context.Background(), l, src)
			if err != nil {
				t.Fatal(err)
			}
			nodes, err := eng.Nodes(context.Background(), l, src)
			if err != nil {
				t.Fatal(err)
			}
			res := complexity.Of(tc.language, src, nodes, file.Symbols)
			var names []string
			for _, s := range file.Symbols {
				names = append(names, s.Name)
			}
			for _, name := range append(slices.Clone(tc.measured), tc.not...) {
				if !slices.Contains(names, name) {
					t.Fatalf("symbol %s missing from %v", name, names)
				}
			}
			for i, s := range file.Symbols {
				switch {
				case slices.Contains(tc.measured, s.Name) && !res[i].OK:
					t.Errorf("%s is unmeasured", s.Name)
				case slices.Contains(tc.not, s.Name) && res[i].OK:
					t.Errorf("%s is measured as %+v", s.Name, res[i].Measure)
				}
			}
			if tc.language == "cobol" && complexity.Supported("cobol") {
				t.Error("cobol is supported")
			}
		})
	}
}

func TestMeasuresAreDeterministic(t *testing.T) {
	for id, files := range fixtures {
		t.Run(id, func(t *testing.T) {
			for _, f := range files {
				p := parse(t, f)
				first := complexity.Of(p.lang.ID, p.src, p.nodes, p.file.Symbols)
				for range 5 {
					if again := complexity.Of(p.lang.ID, p.src, p.nodes, p.file.Symbols); !slices.Equal(again, first) {
						t.Fatalf("%s: %v then %v", f, first, again)
					}
				}
			}
		})
	}
}
