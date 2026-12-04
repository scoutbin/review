package output

import (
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
		for _, h := range f.Hunks {
			b.WriteString("  @@")
			if h.Context != "" {
				b.WriteByte(' ')
				b.WriteString(text.Escape(h.Context))
			}
			b.WriteByte('\n')
			for _, l := range h.Lines {
				sign := "-"
				if l.Added {
					sign = "+"
				}
				b.WriteString("  " + sign + strconv.Itoa(l.Num) + "\t" + text.Escape(l.Text) + "\n")
			}
		}
	}
	return b.String()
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
	b.WriteString("symbols, complexity and API changes: not available for a patch, give a git range\n")
	return b.String()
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
	}{{s.Lockfile, "lockfile"}, {s.Generated, "generated"}, {s.Vendored, "vendored"}, {s.Binary, "binary"}, {s.Minified, "minified"}} {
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
