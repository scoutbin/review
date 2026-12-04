package change

import "github.com/scoutbin/review/internal/patch"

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
