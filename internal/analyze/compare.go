package analyze

import (
	"math"
	"slices"

	"github.com/scoutbin/review/internal/change"
	"github.com/scoutbin/review/internal/patch"
	"github.com/scoutbin/syntax/symbols"
)

// Result is what a file's change reduces to once its symbols are known.
type Result struct {
	Symbols []change.Symbol
	// Refs holds, for each symbol, its index in the base and in the head
	// symbols, or -1 for the side that does not have it.
	Refs    [][2]int
	Outside []patch.Hunk
	API     []change.API
}

type key struct {
	kind      symbols.Kind
	tag       string
	container string
	name      string
}

func keyOf(s symbols.Symbol) key { return key{s.Kind, s.Tag, s.Container, s.Name} }

// entity is a symbol as it stands on both sides. base and head are indexes,
// or -1 for a side without it. pos orders the entities by where they stand in
// the source.
type entity struct {
	base, head int
	lines      []patch.Line
	changed    bool
	pos        [3]int
}

// Compare matches the symbols of both sides of a file by kind, container and
// name, then gives each changed line to the innermost symbol that holds it,
// on the side the line is numbered in. Symbols with the same key are matched
// in order of appearance. A line outside every symbol stays in Outside.
func Compare(file string, base, head []symbols.Symbol, hunks []patch.Hunk) Result {
	ents, ofBase, ofHead := match(base, head)
	var res Result
	for _, h := range hunks {
		out := patch.Hunk{OldStart: h.OldStart, NewStart: h.NewStart, Context: h.Context}
		for _, l := range h.Lines {
			syms, of := base, ofBase
			if l.Added {
				syms, of = head, ofHead
			}
			i := innermost(syms, l.Num)
			if i < 0 {
				out.Lines = append(out.Lines, l)
				continue
			}
			e := &ents[of[i]]
			e.changed = true
			e.lines = append(e.lines, l)
		}
		if len(out.Lines) > 0 {
			res.Outside = append(res.Outside, out)
		}
	}
	slices.SortFunc(ents, func(a, b entity) int { return slices.Compare(a.pos[:], b.pos[:]) })
	for _, e := range ents {
		if s, ok := changed(e, base, head); ok {
			res.Symbols = append(res.Symbols, s)
			res.Refs = append(res.Refs, [2]int{e.base, e.head})
			if !change.IsTest(file) {
				res.API = append(res.API, apiOf(file, e, base, head)...)
			}
		}
	}
	return res
}

// match pairs the symbols of both sides and returns the entities, with the
// entity of each symbol. An entity without a head symbol was removed and
// stands where the next surviving symbol of the base stands.
func match(base, head []symbols.Symbol) (ents []entity, ofBase, ofHead []int) {
	byKey := map[key][]int{}
	for i, s := range base {
		byKey[keyOf(s)] = append(byKey[keyOf(s)], i)
	}
	headOf := make([]int, len(base))
	for i := range headOf {
		headOf[i] = -1
	}
	ofBase, ofHead = make([]int, len(base)), make([]int, len(head))
	for h, s := range head {
		k := keyOf(s)
		e := entity{base: -1, head: h, pos: [3]int{s.StartLine, 1, h}}
		if queue := byKey[k]; len(queue) > 0 {
			e.base, byKey[k] = queue[0], queue[1:]
			headOf[e.base] = h
			ofBase[e.base] = len(ents)
		}
		ofHead[h] = len(ents)
		ents = append(ents, e)
	}
	next := math.MaxInt
	for b := len(base) - 1; b >= 0; b-- {
		if headOf[b] >= 0 {
			next = head[headOf[b]].StartLine
			continue
		}
		ofBase[b] = len(ents)
		ents = append(ents, entity{base: b, head: -1, pos: [3]int{next, 0, b}})
	}
	return ents, ofBase, ofHead
}

// innermost returns the index of the narrowest symbol that holds line, the
// later of two equally narrow ones, or -1.
func innermost(syms []symbols.Symbol, line int) int {
	best := -1
	for i, s := range syms {
		if line < s.StartLine || line > s.EndLine {
			continue
		}
		if best < 0 || s.EndLine-s.StartLine <= syms[best].EndLine-syms[best].StartLine {
			best = i
		}
	}
	return best
}

func kindName(s symbols.Symbol) string {
	if s.Kind == symbols.Other && s.Tag != "" {
		return s.Tag
	}
	return s.Kind.String()
}

// changed returns the symbol an entity stands for, when it changed. A removed
// symbol is described by the base and has no lines.
func changed(e entity, base, head []symbols.Symbol) (change.Symbol, bool) {
	switch {
	case e.head < 0:
		return describe(change.SymbolRemoved, base[e.base], nil), true
	case e.base < 0:
		return describe(change.SymbolAdded, head[e.head], e.lines), true
	case e.changed:
		return describe(change.SymbolModified, head[e.head], e.lines), true
	}
	return change.Symbol{}, false
}

func describe(status string, s symbols.Symbol, lines []patch.Line) change.Symbol {
	return change.Symbol{
		Status: status, Kind: kindName(s), Container: s.Container, Name: s.Name, Signature: s.Signature, Spaced: s.Spaced,
		Exported: s.Exported, Start: s.StartLine, End: s.EndLine, Lines: lines,
	}
}

// apiOf is the API change of an entity that changed: an exported symbol that
// was added or removed, or that changed its signature or its export.
func apiOf(file string, e entity, base, head []symbols.Symbol) []change.API {
	a := change.API{Path: file}
	switch {
	case e.head < 0 && base[e.base].Exported:
		s := base[e.base]
		a.Status, a.Line = change.SymbolRemoved, s.StartLine
		return []change.API{fill(a, s)}
	case e.base < 0 && head[e.head].Exported:
		s := head[e.head]
		a.Status, a.Line = change.SymbolAdded, s.StartLine
		return []change.API{fill(a, s)}
	case e.base >= 0 && e.head >= 0:
		b, h := base[e.base], head[e.head]
		if (b.Exported || h.Exported) && (b.Signature != h.Signature || b.Exported != h.Exported) {
			a.Status, a.Line, a.OldSignature = change.APIChanged, h.StartLine, b.Signature
			return []change.API{fill(a, h)}
		}
	}
	return nil
}

func fill(a change.API, s symbols.Symbol) change.API {
	a.Kind, a.Container, a.Name, a.Signature, a.Spaced = kindName(s), s.Container, s.Name, s.Signature, s.Spaced
	return a
}
