package change

import (
	"github.com/scoutbin/review/internal/complexity"
	"github.com/scoutbin/review/internal/patch"
)

// Status of a changed symbol.
const (
	SymbolAdded    = "added"
	SymbolRemoved  = "removed"
	SymbolModified = "modified"
)

// Status of an API change.
const APIChanged = "changed"

// Symbol is a symbol that changed, with the changed lines inside it. Start and
// End are lines of the head, or of the base for a removed symbol, which has no
// lines.
type Symbol struct {
	Status    string
	Kind      string
	Container string
	Name      string
	Signature string
	// Spaced is whether the source has whitespace between the name and the
	// signature.
	Spaced   bool
	Exported bool
	Start    int
	End      int
	Lines    []patch.Line
	// Complexity is set for a function or a method. It has the measure of each
	// side that has the symbol, or Unmeasured and no measure at all.
	Complexity *Complexity
}

// Complexity is the measure of a function before and after a change. Before is
// nil for an added function and After for a removed one. A function that could
// not be measured, on any side, has neither and is Unmeasured, never zero.
type Complexity struct {
	Before, After *complexity.Measure
	Unmeasured    bool
}

// Changed reports whether the measure differs in the mode.
func (c Complexity) Changed(mode complexity.Mode) bool {
	if c.Unmeasured {
		return false
	}
	switch {
	case c.Before == nil:
		return c.After.Value(mode) > baseline(mode)
	case c.After == nil:
		return true
	}
	return c.Before.Value(mode) != c.After.Value(mode)
}

// baseline is the value of a function with no decision in it.
func baseline(mode complexity.Mode) int {
	if mode == complexity.Cyclomatic {
		return 1
	}
	return 0
}

// API is an exported symbol that was added, removed or changed its signature.
// Status is SymbolAdded, SymbolRemoved or APIChanged. OldSignature is set for a
// change.
type API struct {
	Status       string
	Kind         string
	Container    string
	Name         string
	Signature    string
	OldSignature string
	Spaced       bool
	Path         string
	Line         int
}

// SymbolCounts counts the changed symbols of c by status and by kind.
type SymbolCounts struct {
	Added, Removed, Modified int
	Kinds                    map[string]int
}

// Symbols counts the changed symbols of c.
func (c Change) Symbols() SymbolCounts {
	n := SymbolCounts{Kinds: map[string]int{}}
	for _, f := range c.Files {
		for _, s := range f.Symbols {
			switch s.Status {
			case SymbolAdded:
				n.Added++
			case SymbolRemoved:
				n.Removed++
			default:
				n.Modified++
			}
			n.Kinds[s.Kind]++
		}
	}
	return n
}

// Label is the qualified name followed by the signature.
func (s Symbol) Label() string { return label(s.Container, s.Name, s.Signature, s.Spaced) }

// Label is the qualified name followed by the signature.
func (a API) Label() string { return label(a.Container, a.Name, a.Signature, a.Spaced) }

func label(container, name, signature string, spaced bool) string {
	out := name
	if container != "" {
		out = container + "." + name
	}
	if signature != "" && spaced {
		out += " "
	}
	return out + signature
}
