// Package brief ranks the facts of a change that a reviewer looks at first.
// The ranking is deterministic: facts order by kind, then by size for kinds
// that have one, then by path and line.
package brief

import (
	"cmp"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/scoutbin/review/internal/change"
	"github.com/scoutbin/review/internal/patch"
	"github.com/scoutbin/syntax/lang"
)

// Kind is the type of a fact. The ranks leave room between kinds, and
// Complexity is where the complexity facts rank once they exist.
type Kind string

// Kinds of fact, from the one a reviewer reads first.
const (
	APIRemoved    Kind = "api-removed"
	APIChanged    Kind = "api-changed"
	APIAdded      Kind = "api-added"
	Complexity    Kind = "complexity"
	Untested      Kind = "untested"
	Unparsed      Kind = "unparsed"
	LargeFunction Kind = "large-function"
	LargeFile     Kind = "large-file"
)

var rank = map[Kind]int{
	APIRemoved: 10, APIChanged: 20, APIAdded: 30, Complexity: 40,
	Untested: 50, Unparsed: 60, LargeFunction: 70, LargeFile: 80,
}

// maxLargest bounds the largest files and the largest functions of a patch.
const maxLargest = 5

// Fact is one thing to look at. Line and Symbol are empty when the fact has no
// single place. Size orders the facts of a kind that is ranked by it.
type Fact struct {
	Kind   Kind
	Path   string
	Line   int
	Symbol string
	Detail string
	Size   int
}

// Range returns the ranked facts of a change read from a repository. Files
// deleted as a whole are left out, as they count in aggregate.
func Range(c change.Change) []Fact {
	var facts []Fact
	for _, f := range c.Files {
		if f.Status == patch.Deleted {
			continue
		}
		for _, a := range f.API {
			facts = append(facts, apiFact(a))
		}
		if c.Analyzed && !f.Parsed && f.Added+f.Removed > 0 {
			facts = append(facts, Fact{Kind: Unparsed, Path: f.Path, Size: f.Added + f.Removed,
				Detail: lines(f.Added+f.Removed) + " changed, not parsed"})
		}
	}
	facts = append(facts, untested(c)...)
	return sorted(facts)
}

// Patch returns the ranked facts of a patch, which has no sources: packages
// without a changed test, the functions git names in the hunk headers with the
// most changed lines, and the files with the most.
func Patch(c change.Change) []Fact {
	facts := untested(c)
	var files, funcs []Fact
	type key struct{ path, fn string }
	sizes := map[key]int{}
	for _, f := range c.Files {
		if f.Status == patch.Deleted {
			continue
		}
		if f.Added+f.Removed == 0 {
			continue
		}
		files = append(files, Fact{Kind: LargeFile, Path: f.Path, Size: f.Added + f.Removed,
			Detail: lines(f.Added+f.Removed) + " changed"})
		for _, h := range f.Hunks {
			if fn := strings.TrimSpace(h.Context); fn != "" {
				sizes[key{f.Path, fn}] += len(h.Lines)
			}
		}
	}
	for k, n := range sizes {
		funcs = append(funcs, Fact{Kind: LargeFunction, Path: k.path, Symbol: k.fn, Size: n,
			Detail: lines(n) + " changed"})
	}
	for _, group := range [][]Fact{files, funcs} {
		group = sorted(group)
		facts = append(facts, group[:min(len(group), maxLargest)]...)
	}
	return sorted(facts)
}

func apiFact(a change.API) Fact {
	f := Fact{Path: a.Path, Line: a.Line, Symbol: a.Kind + " " + qualified(a.Container, a.Name)}
	switch a.Status {
	case change.SymbolRemoved:
		f.Kind, f.Detail = APIRemoved, "exported, removed"
	case change.SymbolAdded:
		f.Kind, f.Detail = APIAdded, "exported, added"
	default:
		f.Kind, f.Detail = APIChanged, "exported signature changed"
	}
	return f
}

func qualified(container, name string) string {
	if container == "" {
		return name
	}
	return container + "." + name
}

// untested lists the directories with a changed code file and no changed test
// that covers them.
func untested(c change.Change) []Fact {
	var tests []string
	dirs := map[string]bool{}
	for _, f := range c.Files {
		if f.Status == patch.Deleted {
			continue
		}
		if _, ok := lang.Detect(f.Path, nil); !ok {
			continue
		}
		if change.IsTest(f.Path) {
			tests = append(tests, f.Path)
		} else {
			dirs[path.Dir(f.Path)] = true
		}
	}
	covered := change.Tested(tests)
	var facts []Fact
	for dir := range dirs {
		if !covered(dir) {
			facts = append(facts, Fact{Kind: Untested, Path: dir + "/", Detail: "code changed, no test changed"})
		}
	}
	return facts
}

func sorted(facts []Fact) []Fact {
	slices.SortFunc(facts, func(a, b Fact) int {
		return cmp.Or(cmp.Compare(rank[a.Kind], rank[b.Kind]), cmp.Compare(b.Size, a.Size),
			cmp.Compare(a.Path, b.Path), cmp.Compare(a.Line, b.Line), cmp.Compare(a.Symbol, b.Symbol))
	})
	return facts
}

func lines(n int) string {
	if n == 1 {
		return "1 line"
	}
	return strconv.Itoa(n) + " lines"
}
