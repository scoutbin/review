package change

import (
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/scoutbin/review/internal/patch"
)

var dashes = regexp.MustCompile(`-+`)

// markFormatting returns f with the changed lines that only change formatting
// marked, on a copy of its hunks. A run is the changed lines of a hunk with no
// unchanged line between them. A run is formatting as a whole when it has only
// blank lines, or when the keys of its removed lines joined equal the keys of
// its added lines joined, which covers lines that were rewrapped. FormattingRun
// is set for a rewrap only in Markdown, as elsewhere a line break can change
// meaning. Else the removed and added lines of the run with equal keys pair
// one to one, and each pair is formatting. A line at the end of its file without a newline
// never equals one with it.
func markFormatting(f patch.File) patch.File {
	kr := newKeyer(f.Path)
	hunks := make([]patch.Hunk, len(f.Hunks))
	for i, h := range f.Hunks {
		h.Lines = slices.Clone(h.Lines)
		for a := 0; a < len(h.Lines); {
			b := a + 1
			for b < len(h.Lines) && !h.Lines[b].Start {
				b++
			}
			markRun(h.Lines[a:b], kr)
			a = b
		}
		hunks[i] = h
	}
	f.Hunks = hunks
	return f
}

func markRun(run []patch.Line, kr keyer) {
	keys := make([]string, len(run))
	var removed, added []string
	blank := true
	for i, l := range run {
		keys[i] = kr.of(l.Text)
		if l.NoNewline {
			keys[i] += "\n"
		}
		blank = blank && keys[i] == ""
		if l.Added {
			added = append(added, keys[i])
		} else {
			removed = append(removed, keys[i])
		}
	}
	if blank || len(removed) > 0 && strings.Join(removed, " ") == strings.Join(added, " ") {
		whole := blank || kr.markdown || slices.Equal(removed, added)
		for i := range run {
			run[i].Formatting, run[i].FormattingRun = true, whole
		}
		return
	}
	if len(removed) == 0 || len(added) == 0 {
		for i := range run {
			run[i].Formatting = keys[i] == ""
		}
		return
	}
	pending := map[string][]int{}
	for i, l := range run {
		if !l.Added {
			pending[keys[i]] = append(pending[keys[i]], i)
		}
	}
	for i, l := range run {
		if q := pending[keys[i]]; l.Added && len(q) > 0 {
			run[i].Formatting, run[q[0]].Formatting = true, true
			pending[keys[i]] = q[1:]
		}
	}
}

// keyer turns a line into its key: its whitespace separated fields joined by
// one space, so whitespace inside a line is never removed. The leading
// whitespace stays in the key of a file where indentation has a meaning. In
// Markdown a table separator row has each run of hyphens collapsed and the
// space around its cells dropped, so its alignment colons still count.
type keyer struct{ markdown, indented bool }

func newKeyer(file string) keyer {
	name := strings.ToLower(path.Base(file))
	switch path.Ext(name) {
	case ".md", ".markdown", ".mdx":
		return keyer{markdown: true}
	case ".py", ".pyi", ".yml", ".yaml", ".mk":
		return keyer{indented: true}
	}
	return keyer{indented: name == "makefile"}
}

func (kr keyer) of(s string) string {
	fields := strings.Fields(s)
	if len(fields) == 0 {
		return ""
	}
	joined := strings.Join(fields, " ")
	if kr.indented {
		return s[:len(s)-len(strings.TrimLeftFunc(s, unicode.IsSpace))] + joined
	}
	if !kr.markdown || !strings.Contains(joined, "|") || !strings.Contains(joined, "-") || strings.Trim(joined, "|:- ") != "" {
		return joined
	}
	cells := strings.Split(joined, "|")
	for i, c := range cells {
		cells[i] = dashes.ReplaceAllString(strings.TrimSpace(c), "-")
	}
	return strings.Join(cells, "|")
}
