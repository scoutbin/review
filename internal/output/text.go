package output

import (
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/scoutbin/review/internal/change"
	"github.com/scoutbin/review/internal/patch"
	"github.com/scoutbin/review/internal/text"
)

// StdinHeader is the header line of a patch read from stdin.
const StdinHeader = "review patch from stdin"

// DiffText renders the changed lines of each file.
func DiffText(header string, c change.Change) string {
	var b strings.Builder
	if !intro(&b, header, c) {
		return b.String()
	}
	for _, f := range c.Files {
		if f.Status == patch.Deleted {
			b.WriteString(path(f.File) + " (deleted, " + count(f.Removed, "line") + ")\n")
			continue
		}
		b.WriteString(label(f.File))
		b.WriteByte('\n')
		if !f.Parsed {
			writeHunks(&b, f.Hunks)
			continue
		}
		writeHunks(&b, f.Outside)
		for _, sym := range f.Symbols {
			b.WriteString("  " + sym.Status + " " + sym.Kind + " " + text.Escape(sym.Label()))
			if sym.Status == change.SymbolRemoved {
				b.WriteString("  lines " + strconv.Itoa(sym.Start) + "-" + strconv.Itoa(sym.End))
			}
			b.WriteByte('\n')
			writeLines(&b, "    ", sym.Lines)
		}
	}
	return b.String()
}

func writeHunks(b *strings.Builder, hunks []patch.Hunk) {
	for _, h := range hunks {
		b.WriteString("  @@")
		if h.Context != "" {
			b.WriteByte(' ')
			b.WriteString(text.Escape(h.Context))
		}
		b.WriteByte('\n')
		writeLines(b, "  ", h.Lines)
	}
}

func writeLines(b *strings.Builder, indent string, lines []patch.Line) {
	for _, l := range lines {
		sign := "-"
		if l.Added {
			sign = "+"
		}
		b.WriteString(indent + sign + strconv.Itoa(l.Num) + "\t" + text.Escape(l.Text) + "\n")
	}
}

var statusOrder = []patch.Status{patch.Modified, patch.Added, patch.Deleted, patch.Renamed, patch.ModeOnly}

// SummaryText renders the files by status, the totals and the tests.
func SummaryText(header string, c change.Change) string {
	var b strings.Builder
	if !intro(&b, header, c) {
		return b.String()
	}
	var added, removed int
	for _, status := range statusOrder {
		n := 0
		for _, f := range c.Files {
			if f.Status != status {
				continue
			}
			if n == 0 {
				b.WriteString(string(status) + ":\n")
			}
			n++
			b.WriteString("  " + path(f.File))
			if f.Added+f.Removed > 0 {
				b.WriteString(" +" + strconv.Itoa(f.Added) + " -" + strconv.Itoa(f.Removed))
			}
			b.WriteByte('\n')
			added += f.Added
			removed += f.Removed
		}
	}
	b.WriteString("total: " + count(len(c.Files), "file") + " +" + strconv.Itoa(added) + " -" + strconv.Itoa(removed) + "\n")
	t := c.Tests()
	switch {
	case t.Alongside:
		b.WriteString("tests: changed alongside other files (" + count(t.TestFiles, "test file") + ", " + count(t.OtherFiles, "other file") + ")\n")
	case t.TestFiles > 0:
		b.WriteString("tests: only test files changed (" + count(t.TestFiles, "test file") + ")\n")
	default:
		b.WriteString("tests: not changed (" + count(t.OtherFiles, "other file") + ")\n")
	}
	if !c.Analyzed {
		b.WriteString("symbols, complexity and API changes: not available\n")
		return b.String()
	}
	writeSymbols(&b, c)
	writeAPI(&b, c)
	b.WriteString("complexity: not available\n")
	return b.String()
}

func writeSymbols(b *strings.Builder, c change.Change) {
	n := c.Symbols()
	total := n.Added + n.Removed + n.Modified
	b.WriteString("symbols: " + strconv.Itoa(total) + " changed")
	if total > 0 {
		b.WriteString(" (added " + strconv.Itoa(n.Added) + ", modified " + strconv.Itoa(n.Modified) + ", removed " + strconv.Itoa(n.Removed))
		for _, kind := range slices.Sorted(maps.Keys(n.Kinds)) {
			b.WriteString("; " + kind + " " + strconv.Itoa(n.Kinds[kind]))
		}
		b.WriteByte(')')
	}
	b.WriteByte('\n')
	for _, f := range c.Files {
		if len(f.Symbols) > 0 && (f.Status == patch.Added || f.Status == patch.Deleted) {
			kinds := map[string]int{}
			for _, s := range f.Symbols {
				kinds[s.Kind]++
			}
			var parts []string
			for _, kind := range slices.Sorted(maps.Keys(kinds)) {
				parts = append(parts, strconv.Itoa(kinds[kind])+" "+kind)
			}
			b.WriteString("  " + text.Escape(f.Path) + " (" + string(f.Status) + " file): " + f.Symbols[0].Status + " " + strings.Join(parts, ", ") + "\n")
			continue
		}
		for _, s := range f.Symbols {
			b.WriteString("  " + s.Status + " " + s.Kind + " " + text.Escape(f.Path) + ":" + strconv.Itoa(s.Start) + " " + text.Escape(s.Label()) + "\n")
		}
	}
	if c.Unparsed > 0 {
		b.WriteString("unparsed: " + count(c.Unparsed, "file") + ", shown as plain hunks in diff\n")
	}
}

func writeAPI(b *strings.Builder, c change.Change) {
	var n int
	for _, f := range c.Files {
		n += len(f.API)
	}
	b.WriteString("api changes: " + strconv.Itoa(n) + "\n")
	for _, f := range c.Files {
		for _, a := range f.API {
			b.WriteString("  " + a.Status + " " + a.Kind + " " + text.Escape(a.Path) + ":" + strconv.Itoa(a.Line) + " " + text.Escape(a.Label()))
			if a.Status == change.APIChanged {
				b.WriteString(" (was " + text.Escape(a.OldSignature) + ")")
			}
			b.WriteByte('\n')
		}
	}
}

// intro writes the header and the skipped counts. It reports whether any file
// is left to show.
func intro(b *strings.Builder, header string, c change.Change) bool {
	b.WriteString(header + "\n")
	if len(c.Files) == 0 && c.Skipped.Total() == 0 {
		b.WriteString("no changes\n")
		return false
	}
	b.WriteString("skipped: " + skipped(c.Skipped) + "\n")
	if len(c.Files) == 0 {
		b.WriteString("no reviewable files\n")
		return false
	}
	return true
}

func skipped(s change.Skipped) string {
	var parts []string
	for _, r := range []struct {
		n    int
		name string
	}{{s.Lockfile, "lockfile"}, {s.Generated, "generated"}, {s.Vendored, "vendored"}, {s.Binary, "binary"}, {s.Minified, "minified"}, {s.Large, "large"}} {
		if r.n > 0 {
			parts = append(parts, strconv.Itoa(r.n)+" "+r.name)
		}
	}
	if len(parts) == 0 {
		return "none"
	}
	return strings.Join(parts, ", ")
}

func path(f patch.File) string {
	if f.OldPath != "" {
		return text.Escape(f.OldPath) + " -> " + text.Escape(f.Path)
	}
	return text.Escape(f.Path)
}

func label(f patch.File) string { return path(f) + " (" + string(f.Status) + ")" }

func count(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return strconv.Itoa(n) + " " + noun + "s"
}
