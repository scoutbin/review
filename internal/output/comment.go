package output

import (
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"

	"github.com/scoutbin/review/internal/brief"
	"github.com/scoutbin/review/internal/change"
	"github.com/scoutbin/review/internal/patch"
	"github.com/scoutbin/review/internal/text"
)

// CommentMarker is the first line of a pull request comment, so a workflow can
// find the comment it wrote.
const CommentMarker = "<!-- scoutbin/review -->"

// maxComment is the size cap of a comment body in bytes, below the 65,536
// characters GitHub accepts.
const maxComment = 60000

// commentReserve leaves room for the details block and the line that reports
// the items left out.
const commentReserve = 200

// SummaryComment renders the brief as the markdown body of a pull request
// comment. Every value of the change is a code span, so a path or a name
// cannot render as a link, an image, HTML or a mention. With prURL, the files
// link to their place in the pull request. A body over maxComment loses whole
// items from the end of the facts to look at.
func SummaryComment(header string, c change.Change, all bool, prURL string) string {
	rest, _ := strings.CutPrefix(header, "review ")
	line := "**review** " + codeSpan(rest) + ": " + commentCounts(c)
	if len(c.Files) == 0 && len(c.Sensitive) == 0 && len(c.Secrets) == 0 {
		return CommentMarker + "\n" + line + "\n"
	}
	var facts []brief.Fact
	if c.Analyzed {
		facts = brief.Range(c)
	} else {
		facts = brief.Patch(c)
	}
	head := CommentMarker + "\n" + line + "\n\n#### Look at\n\n"
	tail := "\n#### Counts\n\n" + countLines(c)

	items := commentItems(facts, newLinker(c, prURL))
	if len(items) == 0 {
		return head + "nothing flagged\n" + tail
	}
	budget := maxComment - len(head) - len(tail) - commentReserve
	kept, size := 0, 0
	for _, it := range items {
		if size+len(it.text) > budget {
			break
		}
		size += len(it.text)
		kept++
	}
	cut := items[kept:]
	items = items[:kept]
	visible := len(items)
	if !all {
		visible = 0
		for n := 0; visible < len(items) && n+items[visible].facts <= maxLookAt; visible++ {
			n += items[visible].facts
		}
	}
	var b strings.Builder
	b.WriteString(head)
	for _, it := range items[:visible] {
		b.WriteString(it.text)
	}
	if hidden := items[visible:]; len(hidden) > 0 {
		b.WriteString("\n<details><summary>" + strconv.Itoa(factCount(hidden)) + " more to look at</summary>\n\n")
		for _, it := range hidden {
			b.WriteString(it.text)
		}
		b.WriteString("\n</details>\n")
	}
	if len(cut) > 0 {
		b.WriteString("\nand " + strconv.Itoa(factCount(cut)) + " more, not shown (60,000 byte limit)\n")
	}
	b.WriteString(tail)
	return b.String()
}

// item is a fact to look at with the facts nested under it, as markdown lines.
type item struct {
	text  string
	facts int
}

func factCount(items []item) int {
	n := 0
	for _, it := range items {
		n += it.facts
	}
	return n
}

// commentItems keeps the order of the facts. The dependency and workflow facts
// that follow a sensitive file of the same path nest under it.
func commentItems(facts []brief.Fact, l linker) []item {
	var items []item
	for i := 0; i < len(facts); i++ {
		f := facts[i]
		it := item{text: "- " + l.top(f) + "\n", facts: 1}
		for f.Kind == brief.Sensitive && i+1 < len(facts) && nested(facts[i+1], f.Path) {
			i++
			it.text += "  - " + child(facts[i]) + "\n"
			it.facts++
		}
		items = append(items, it)
	}
	return items
}

func nested(f brief.Fact, path string) bool {
	return f.Path == path && (f.Kind == brief.Dependency || f.Kind == brief.Workflow)
}

// top is the line of a fact: where it is, what it is about, what happened.
func (l linker) top(f brief.Fact) string {
	parts := []string{l.place(f)}
	sym := render(f.SymbolParts)
	if f.Kind == brief.Secret {
		sym = "secret on line " + strconv.Itoa(f.Line) + ":"
	}
	for _, s := range []string{sym, render(f.DetailParts)} {
		if s != "" {
			parts = append(parts, s)
		}
	}
	return strings.Join(parts, " ")
}

// child is the line of a fact nested under its file. The wording that names the
// place of a finding in a workflow is dropped, as the file is above it.
func child(f brief.Fact) string {
	detail := render(f.DetailParts)
	if len(f.SymbolParts) == 0 || len(f.SymbolParts) == 1 && !f.SymbolParts[0].Value {
		return detail
	}
	return render(f.SymbolParts) + ": " + detail
}

// render sets the values of the change apart as code spans.
func render(p change.Parts) string {
	var b strings.Builder
	for _, x := range p {
		if x.Value {
			b.WriteString(codeSpan(x.Text))
		} else {
			b.WriteString(x.Text)
		}
	}
	return b.String()
}

// codeSpan writes a value of the change as an inline code span. The fence is one
// backtick longer than any run in the value, so nothing in the value ends it.
func codeSpan(v string) string {
	v = text.Escape(v)
	if v == "" {
		return "(empty)"
	}
	fence := strings.Repeat("`", longestRun(v, '`')+1)
	if v[0] == '`' || v[len(v)-1] == '`' || strings.Trim(v, " ") == "" {
		v = " " + v + " "
	}
	return fence + v + fence
}

func longestRun(s string, c byte) int {
	longest, run := 0, 0
	for i := range len(s) {
		if s[i] != c {
			run = 0
			continue
		}
		run++
		longest = max(longest, run)
	}
	return longest
}

// linker links the files of a pull request. Without a URL it links nothing.
type linker struct {
	prURL string
	files map[string][]patch.Hunk
}

func newLinker(c change.Change, prURL string) linker {
	l := linker{prURL: prURL, files: map[string][]patch.Hunk{}}
	for _, f := range c.Files {
		l.files[f.Path] = f.Hunks
	}
	return l
}

// place is the path of a fact as a link to its file in the pull request, to
// its line when that line is changed in the patch. A directory has no file to
// link. A fact of the old side links the old path and line.
func (l linker) place(f brief.Fact) string {
	if l.prURL == "" || f.Kind == brief.Untested {
		return codeSpan(f.Path)
	}
	file := f.Path
	if f.OldSide && f.OldPath != "" {
		file = f.OldPath
	}
	sum := sha256.Sum256([]byte(file))
	url := l.prURL + "/files#diff-" + hex.EncodeToString(sum[:])
	if f.Line > 0 && l.changed(f) {
		side := "R"
		if f.OldSide {
			side = "L"
		}
		url += side + strconv.Itoa(f.Line)
	}
	return "[" + codeSpan(f.Path) + "](" + url + ")"
}

// changed is whether the line of a fact is an added line of the patch, or a
// removed one for a fact of the old side.
func (l linker) changed(f brief.Fact) bool {
	for _, h := range l.files[f.Path] {
		for _, ln := range h.Lines {
			if ln.Num == f.Line && ln.Added != f.OldSide {
				return true
			}
		}
	}
	return false
}

// commentCounts is the counts of the header line.
func commentCounts(c change.Change) string {
	out := count(len(c.Files), "file")
	if c.Analyzed {
		n := c.Symbols()
		out += ", " + count(n.Added+n.Removed+n.Modified, "symbol") + " changed"
		if parts := tallies(tally{n.Added, "added"}, tally{n.Removed, "removed"}, tally{n.Modified, "modified"}); parts != "" {
			out += " (" + parts + ")"
		}
	} else {
		var added, removed int
		for _, f := range c.Files {
			added += f.Added
			removed += f.Removed
		}
		if lines := plusMinus(added, removed); lines != "" {
			out += ", " + lines
		}
	}
	if c.Skipped.Total() > 0 {
		out += ", skipped: " + skipped(c.Skipped)
	}
	return out
}

// countLines is one line for each count that is not zero, except tests, which
// always say whether a test changed.
func countLines(c change.Change) string {
	var b strings.Builder
	line := func(label, body string) {
		if body != "" {
			b.WriteString("- " + label + ": " + body + "\n")
		}
	}
	if c.Analyzed {
		added, removed, changed := apiCounts(c)
		line("API", tallies(tally{added, "added"}, tally{removed, "removed"}, tally{changed, "signature changed"}))
	}
	if len(c.Sensitive) > 0 {
		line("Sensitive", sensitiveCounts(c.Sensitive))
	}
	if len(c.Secrets)+c.SecretsUnlisted > 0 {
		line("Secrets", secretsCounts(c))
	}
	line("Tests", testsCounts(c.Tests()))
	if !c.Analyzed {
		line("Note", "symbols, API and complexity need a git range")
		return b.String()
	}
	t := c.Complexity()
	var parts []string
	if t.Functions > 0 {
		parts = append(parts, count(t.Functions, "function")+" changed")
		if cyc := plusMinus(t.Up, t.Down); cyc != "" {
			parts = append(parts, "cyclomatic "+cyc)
		}
		parts = append(parts, "max nesting "+strconv.Itoa(t.MaxNesting))
	}
	if t.Unmeasured > 0 {
		parts = append(parts, strconv.Itoa(t.Unmeasured)+" unmeasured")
	}
	line("Complexity", strings.Join(parts, ", "))
	if c.Unparsed > 0 {
		line("Unparsed", count(c.Unparsed, "file"))
	}
	return b.String()
}

type tally struct {
	n    int
	word string
}

// tallies lists the counts that are not zero.
func tallies(ts ...tally) string {
	var parts []string
	for _, t := range ts {
		if t.n > 0 {
			parts = append(parts, strconv.Itoa(t.n)+" "+t.word)
		}
	}
	return strings.Join(parts, ", ")
}

// plusMinus is "+A -R" without the side that is zero.
func plusMinus(added, removed int) string {
	var parts []string
	if added > 0 {
		parts = append(parts, "+"+strconv.Itoa(added))
	}
	if removed > 0 {
		parts = append(parts, "-"+strconv.Itoa(removed))
	}
	return strings.Join(parts, " ")
}
