package analyze

import (
	"math"
	"path"
	"slices"
	"strings"
	"unicode"

	"github.com/scoutbin/review/internal/change"
	"github.com/scoutbin/review/internal/patch"
	"github.com/scoutbin/syntax/lang/bash"
	"github.com/scoutbin/syntax/lang/golang"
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
// in order of appearance. A symbol holds the comment lines directly above it
// too. A line outside every symbol stays in Outside.
func Compare(file, langID string, baseSide, headSide side, hunks []patch.Hunk) Result {
	base, head := baseSide.File.Symbols, headSide.File.Symbols
	ents, ofBase, ofHead := match(base, head)
	docs, docsHead := docStarts(baseSide.Src, base), docStarts(headSide.Src, head)
	var res Result
	for _, h := range hunks {
		out := patch.Hunk{OldStart: h.OldStart, NewStart: h.NewStart, Context: h.Context}
		taken := map[int]int{}
		for n, l := range h.Lines {
			syms, from, of := base, docs, ofBase
			if l.Added {
				syms, from, of = head, docsHead, ofHead
			}
			i := innermost(syms, from, l.Num)
			if i < 0 {
				out.Lines = append(out.Lines, l)
				continue
			}
			e := &ents[of[i]]
			if at, ok := taken[of[i]]; !ok || at != n-1 {
				l.Start = true
			}
			taken[of[i]] = n
			e.changed = true
			e.lines = append(e.lines, l)
		}
		if len(out.Lines) > 0 {
			res.Outside = append(res.Outside, out)
		}
	}
	slices.SortFunc(ents, func(a, b entity) int { return slices.Compare(a.pos[:], b.pos[:]) })
	for _, e := range ents {
		if s, ok := changed(e, base, head, docs); ok {
			res.Symbols = append(res.Symbols, s)
			res.Refs = append(res.Refs, [2]int{e.base, e.head})
			if !change.IsTest(file) {
				res.API = append(res.API, apiOf(file, langID, e, base, head)...)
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
// later of two equally narrow ones, or -1. A symbol starts at its entry in
// from.
func innermost(syms []symbols.Symbol, from []int, line int) int {
	best := -1
	for i, s := range syms {
		if line < from[i] || line > s.EndLine {
			continue
		}
		if best < 0 || s.EndLine-from[i] <= syms[best].EndLine-from[best] {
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
// symbol is described by the base, has no lines, and its range starts at its
// comment (docs holds where the comment of each base symbol starts).
func changed(e entity, base, head []symbols.Symbol, docs []int) (change.Symbol, bool) {
	switch {
	case e.head < 0:
		s := describe(change.SymbolRemoved, base[e.base], nil)
		s.Start = docs[e.base]
		return s, true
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

// apiOf is the API change of an entity that changed: a public symbol that was
// added or removed, or that changed its signature or its publicness.
func apiOf(file, langID string, e entity, base, head []symbols.Symbol) []change.API {
	a := change.API{Path: file}
	switch {
	case e.head < 0 && isAPI(file, langID, base[e.base], base):
		s := base[e.base]
		a.Status, a.Line = change.SymbolRemoved, s.StartLine
		return []change.API{fill(a, s)}
	case e.base < 0 && isAPI(file, langID, head[e.head], head):
		s := head[e.head]
		a.Status, a.Line = change.SymbolAdded, s.StartLine
		return []change.API{fill(a, s)}
	case e.base >= 0 && e.head >= 0:
		b, h := base[e.base], head[e.head]
		pb, ph := isAPI(file, langID, b, base), isAPI(file, langID, h, head)
		if (pb || ph) && (pb != ph || normalizeSignature(b.Signature) != normalizeSignature(h.Signature)) {
			a.Status, a.Line, a.OldSignature = change.APIChanged, h.StartLine, b.Signature
			return []change.API{fill(a, h)}
		}
	}
	return nil
}

// isAPI reports whether s is public API of its file. Syntax marks a name
// exported by its spelling alone, so this drops what the language keeps out of
// reach: Bash scripts, files under a scripts directory, Go internal packages, and members of an unexported
// type. A container that is missing or ambiguous in the file does not count.
func isAPI(file, langID string, s symbols.Symbol, side []symbols.Symbol) bool {
	if !s.Exported || langID == bash.ID || isScript(file) {
		return false
	}
	if langID == golang.ID && slices.Contains(strings.Split(path.Dir(file), "/"), "internal") {
		return false
	}
	if s.Container == "" {
		return true
	}
	var owner *symbols.Symbol
	for i, o := range side {
		if o.Name != s.Container || !isTypeLike(o.Kind) {
			continue
		}
		if owner != nil {
			return true
		}
		owner = &side[i]
	}
	return owner == nil || owner.Exported
}

func isScript(file string) bool {
	first, _, _ := strings.Cut(file, "/")
	return first == "scripts" || first == "script"
}

func isTypeLike(k symbols.Kind) bool {
	switch k {
	case symbols.Class, symbols.Interface, symbols.Type, symbols.Enum, symbols.Module:
		return true
	}
	return false
}

var closers = strings.NewReplacer(",)", ")", ",]", "]", ",}", "}", ",>", ">")

// normalizeSignature drops the whitespace that does not separate two words and
// a comma before a closing bracket, so that a reflow of a signature over
// lines compares equal to the original.
func normalizeSignature(sig string) string {
	var b strings.Builder
	var prev rune
	space := false
	for _, r := range sig {
		if unicode.IsSpace(r) {
			space = true
			continue
		}
		if space && isWord(prev) && isWord(r) {
			b.WriteByte(' ')
		}
		space = false
		b.WriteRune(r)
		prev = r
	}
	return closers.Replace(b.String())
}

func isWord(r rune) bool { return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) }

func fill(a change.API, s symbols.Symbol) change.API {
	a.Kind, a.Container, a.Name, a.Signature, a.Spaced = kindName(s), s.Container, s.Name, s.Signature, s.Spaced
	return a
}
