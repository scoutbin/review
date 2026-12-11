// Package complexity measures the functions of a file from its syntax tree:
// the cyclomatic complexity and the nesting depth. A language has a table of
// node kinds by role, and a function in a language without one, or one that
// cannot be read exactly, is unmeasured.
package complexity

import (
	"bytes"
	"slices"

	"github.com/scoutbin/syntax/engine"
	"github.com/scoutbin/syntax/symbols"
)

// Measure is the complexity of a function.
type Measure struct {
	Cyclomatic int
	Nesting    int
}

// Mode is a way to measure. Both modes are always reported.
type Mode string

// The modes.
const (
	Cyclomatic Mode = "cyclomatic"
	Nesting    Mode = "nesting"
)

// Modes lists the modes in the order they are reported.
var Modes = []Mode{Cyclomatic, Nesting}

// Value is the measure in a mode.
func (m Measure) Value(mode Mode) int {
	if mode == Nesting {
		return m.Nesting
	}
	return m.Cyclomatic
}

// Level says how a value stands against the thresholds of its mode.
type Level int

// The levels, from the lowest.
const (
	Below Level = iota
	Warn
	Max
)

func (l Level) String() string { return [...]string{"below", "warn", "max"}[l] }

// Threshold is the value from which the levels Warn and Max are reached.
type Threshold struct {
	Warn int `json:"warn"`
	Max  int `json:"max"`
}

// Thresholds holds the threshold of each mode.
var Thresholds = map[Mode]Threshold{
	Cyclomatic: {Warn: 10, Max: 20},
	Nesting:    {Warn: 4, Max: 6},
}

// At returns the value from which level l is reached.
func (t Threshold) At(l Level) int {
	if l == Max {
		return t.Max
	}
	return t.Warn
}

// LevelOf returns the level of the value v in mode.
func LevelOf(mode Mode, v int) Level {
	t := Thresholds[mode]
	switch {
	case v >= t.Max:
		return Max
	case v >= t.Warn:
		return Warn
	}
	return Below
}

// Result is the measure of one symbol. OK is false when it was not measured.
type Result struct {
	Measure
	OK bool
}

// Supported reports whether the language has a table.
func Supported(language string) bool {
	_, ok := tables[language]
	return ok
}

// Roles lists the node kinds a table uses, by role, for checks of the table
// against real syntax trees. The role default holds the kinds that mark a
// default arm.
func Roles(language string) map[string][]string {
	s, ok := specs[language]
	if !ok {
		return nil
	}
	roles := map[string][]string{
		"branch": s.branch, "loop": s.loop, "catch": s.catch, "ternary": s.ternary, "function": s.function,
		"else": append([]string{"else"}, s.elseNodes...), "default": slices.Clone(s.defaults), "logical": s.logical,
	}
	for _, c := range s.cases {
		roles["case"] = append(roles["case"], c.kind)
		for _, k := range []string{c.child, c.only} {
			if k != "" {
				roles["default"] = append(roles["default"], k)
			}
		}
	}
	return roles
}

type role uint8

const (
	none role = iota
	branch
	loop
	catch
	ternary
	caseArm
	logical
)

type table struct {
	spec
	roles map[string]role
	cases map[string]caseSpec
	sets  struct{ function, elif, elseNodes, logical, logicalIn map[string]bool }
}

var tables = func() map[string]table {
	set := func(kinds []string) map[string]bool {
		m := map[string]bool{}
		for _, k := range kinds {
			m[k] = true
		}
		return m
	}
	out := map[string]table{}
	for id, s := range specs {
		t := table{spec: s, roles: map[string]role{}, cases: map[string]caseSpec{}}
		for _, rk := range []struct {
			r     role
			kinds []string
		}{{branch, s.branch}, {loop, s.loop}, {catch, s.catch}, {ternary, s.ternary}} {
			for _, k := range rk.kinds {
				t.roles[k] = rk.r
			}
		}
		for _, c := range s.cases {
			t.cases[c.kind] = c
		}
		t.sets.function, t.sets.elif, t.sets.elseNodes = set(s.function), set(s.elif), set(s.elseNodes)
		t.sets.logical, t.sets.logicalIn = set(s.logical), set(s.logicalIn)
		out[id] = t
	}
	return out
}()

// roleOf returns what node i counts as.
func (t table) roleOf(nodes []engine.Node, i int, src []byte, parent int) role {
	n := nodes[i]
	if r, ok := t.roles[n.Kind]; ok {
		return r
	}
	if c, ok := t.cases[n.Kind]; ok {
		if t.isDefault(nodes, i, c, src) {
			return none
		}
		return caseArm
	}
	if !n.Named && t.sets.logical[n.Kind] && parent >= 0 && t.sets.logicalIn[nodes[parent].Kind] {
		return logical
	}
	return none
}

// isDefault reports whether the case arm at i is a default arm.
func (t table) isDefault(nodes []engine.Node, i int, c caseSpec, src []byte) bool {
	if c.child == "" {
		return false
	}
	d := nodes[i].Depth
	for j := i + 1; j < len(nodes) && nodes[j].Depth > d; j++ {
		ch := nodes[j]
		if ch.Depth != d+1 || ch.Kind != c.child || (c.text != "" && string(src[ch.Start:ch.End]) != c.text) {
			continue
		}
		if c.only == "" {
			return true
		}
		kids := 0
		var kid string
		for k := j + 1; k < len(nodes) && nodes[k].Depth > ch.Depth; k++ {
			if nodes[k].Depth == ch.Depth+1 {
				kids, kid = kids+1, nodes[k].Kind
			}
		}
		if kids == 1 && kid == c.only {
			return true
		}
	}
	return false
}

// chained reports whether a branch continues the chain of a branch before it,
// as an else if or an elif does. It does not nest.
func (t table) chained(nodes []engine.Node, i, parent, prev int) bool {
	if t.sets.elif[nodes[i].Kind] {
		return true
	}
	if parent >= 0 && t.sets.elseNodes[nodes[parent].Kind] {
		return true
	}
	return prev >= 0 && nodes[prev].Kind == "else" && !nodes[prev].Named
}

type openFunc struct{ sym, end int }

type construct struct{ depth, owner, level int }

// Of measures the callable symbols of a file, given the nodes of its tree and
// its source. The result has one entry per symbol, and OK only for a callable
// symbol whose function was found and holds no syntax error.
//
// A symbol has lines and no byte range, so its function is the outermost
// function node within its lines, which stays exact when other code shares a
// line or a decorator comes first. A decision node counts toward the innermost
// function symbol that holds it by byte range. A function node that is no
// symbol, such as a closure or a lambda, belongs to the symbol around it, and
// so does the nesting inside it.
//
// Cyclomatic complexity is 1 plus one for each branch, loop, catch, ternary,
// case arm that is not the default, and logical operator. Nesting is the most
// branches, loops and catches that enclose one another within the function,
// the construct itself included. A branch that continues a chain, as an else
// if does, takes the level of the branch that opens the chain.
func Of(language string, src []byte, nodes []engine.Node, syms []symbols.Symbol) []Result {
	out := make([]Result, len(syms))
	t, ok := tables[language]
	if !ok {
		return out
	}
	starts := lineStarts(src)
	symOf := functionNodes(t, nodes, syms, starts)
	cyc := make([]int, len(syms))
	nest := make([]int, len(syms))
	broken := make([]bool, len(syms))
	var owners []openFunc
	var constructs []construct
	var path, last []int
	for i, n := range nodes {
		for len(owners) > 0 && owners[len(owners)-1].end <= n.Start {
			owners = owners[:len(owners)-1]
		}
		if k, ok := symOf[i]; ok {
			owners = append(owners, openFunc{k, n.End})
			cyc[k] = 1
		}
		prev := -1
		if n.Depth < len(last) {
			prev = last[n.Depth]
		}
		last = append(last[:min(n.Depth, len(last))], i)
		path = append(path[:min(n.Depth, len(path))], i)
		for len(constructs) > 0 && constructs[len(constructs)-1].depth >= n.Depth {
			constructs = constructs[:len(constructs)-1]
		}
		if len(owners) == 0 {
			continue
		}
		owner := owners[len(owners)-1].sym
		if n.Kind == "ERROR" {
			broken[owner] = true
		}
		parent := -1
		if n.Depth > 0 {
			parent = path[n.Depth-1]
		}
		r := t.roleOf(nodes, i, src, parent)
		if r == none {
			continue
		}
		cyc[owner]++
		if r == branch || r == loop || r == catch {
			level := 0
			if top := len(constructs) - 1; top >= 0 && constructs[top].owner == owner {
				level = constructs[top].level
			}
			if r != branch || !t.chained(nodes, i, parent, prev) {
				level++
			}
			constructs = append(constructs, construct{n.Depth, owner, level})
			nest[owner] = max(nest[owner], level)
		}
	}
	found := map[int]bool{}
	for _, k := range symOf {
		found[k] = true
	}
	for k := range syms {
		out[k] = Result{Measure{cyc[k], nest[k]}, found[k] && !broken[k]}
	}
	return out
}

// functionNodes maps the index of the function node of each callable symbol
// to the symbol.
func functionNodes(t table, nodes []engine.Node, syms []symbols.Symbol, starts []int) map[int]int {
	var fns []int
	for i, n := range nodes {
		if t.sets.function[n.Kind] {
			fns = append(fns, i)
		}
	}
	out := map[int]int{}
	for k, s := range syms {
		if !s.Kind.Callable() {
			continue
		}
		best := -1
		for _, i := range fns {
			n := nodes[i]
			if lineOf(starts, n.Start) < s.StartLine || lineOf(starts, max(n.Start, n.End-1)) > s.EndLine {
				continue
			}
			if _, taken := out[i]; !taken && (best < 0 || n.End-n.Start > nodes[best].End-nodes[best].Start) {
				best = i
			}
		}
		if best >= 0 {
			out[best] = k
		}
	}
	return out
}

func lineStarts(src []byte) []int {
	starts := []int{0}
	for off := 0; ; {
		i := bytes.IndexByte(src[off:], '\n')
		if i < 0 {
			return starts
		}
		off += i + 1
		starts = append(starts, off)
	}
}

// lineOf returns the line, counting from 1, of a byte offset.
func lineOf(starts []int, off int) int {
	i, _ := slices.BinarySearch(starts, off+1)
	return i
}
