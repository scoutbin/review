package output

import (
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/scoutbin/review/internal/brief"
	"github.com/scoutbin/review/internal/change"
	"github.com/scoutbin/review/internal/complexity"
	"github.com/scoutbin/review/internal/patch"
	"github.com/scoutbin/review/internal/secret"
	"github.com/scoutbin/review/internal/text"
)

// StdinHeader is the header line of a patch read from stdin.
const StdinHeader = "review patch from stdin"

// DiffText renders the changed lines of each file.
func DiffText(header string, c change.Change) string {
	var b strings.Builder
	if !intro(&b, header, c, true) {
		return b.String()
	}
	for _, f := range c.Files {
		if f.Status == patch.Deleted {
			b.WriteString(path(f.File) + " (deleted, " + count(f.Removed, "line") + ")\n")
			continue
		}
		b.WriteString(label(f.File))
		b.WriteByte('\n')
		if !f.Parsed || f.Status == patch.Added {
			writeHunks(&b, f.Hunks)
			continue
		}
		writeHunks(&b, f.Outside)
		for _, sym := range f.Symbols {
			b.WriteString(sym.Status + " " + sym.Kind + " " + text.Escape(sym.Label()))
			if sym.Status == change.SymbolRemoved {
				b.WriteString("  lines " + strconv.Itoa(sym.Start) + "-" + strconv.Itoa(sym.End))
			}
			b.WriteString(cyclomaticNote(sym.Complexity))
			b.WriteByte('\n')
			for _, rows := range hunkRows(sym.Lines) {
				writeHunk(&b, rows, "")
			}
		}
	}
	return b.String()
}

func writeHunks(b *strings.Builder, hunks []patch.Hunk) {
	for _, h := range hunks {
		for i, rows := range hunkRows(h.Lines) {
			context := ""
			if i == 0 && h.Context != "" {
				context = text.Escape(h.Context)
			}
			writeHunk(b, rows, context)
		}
	}
}

// runs splits lines into the runs of changed lines that stand together: a
// patch run starts a run, and so do a gap in the numbers and a removed line
// after an added one. A line with context below it ends its run, so lines that
// a symbol filter made neighbours stay apart.
func runs(lines []patch.Line) [][]patch.Line {
	var out [][]patch.Line
	for i, l := range lines {
		if i > 0 {
			prev := lines[i-1]
			if !l.Start && prev.After == nil && (prev.Added == l.Added && l.Num == prev.Num+1 || !prev.Added && l.Added) {
				out[len(out)-1] = append(out[len(out)-1], l)
				continue
			}
		}
		out = append(out, []patch.Line{l})
	}
	return out
}

// row is a line as it is shown: changed, or the unchanged line around a run.
// Old and New are its numbers in each file, 0 where it is not in that file.
type row struct {
	sign      byte
	old, new  int
	text      string
	noNewline bool
	// formatting is set on the one row that stands for a run of formatting
	// only lines.
	formatting *formattingRun
}

// formattingRun is a run of formatting only lines, which is shown as its
// count and the line ranges it spans. A side with no lines has no range.
type formattingRun struct {
	count    int
	old, new lineRange
}

func formattingOf(run []patch.Line) row {
	f := &formattingRun{count: len(run)}
	for _, l := range run {
		r := &f.old
		if l.Added {
			r = &f.new
		}
		if r.Start == 0 {
			r.Start = l.Num
		}
		r.End = l.Num
	}
	return row{formatting: f}
}

func (f formattingRun) String() string {
	var sides []string
	if f.old.Start > 0 {
		sides = append(sides, "old "+strconv.Itoa(f.old.Start)+"-"+strconv.Itoa(f.old.End))
	}
	if f.new.Start > 0 {
		sides = append(sides, "new "+strconv.Itoa(f.new.Start)+"-"+strconv.Itoa(f.new.End))
	}
	return "formatting only, " + count(f.count, "line") + " (" + strings.Join(sides, ", ") + ")"
}

func formatted(run []patch.Line) bool {
	return slices.IndexFunc(run, func(l patch.Line) bool { return !l.FormattingRun }) < 0
}

func contextRow(c *patch.Context) row {
	return row{sign: ' ', old: c.Old, new: c.New, text: c.Text, noNewline: c.NoNewline}
}

func changedRow(l patch.Line) row {
	if l.Added {
		return row{sign: '+', new: l.Num, text: l.Text, noNewline: l.NoNewline}
	}
	return row{sign: '-', old: l.Num, text: l.Text, noNewline: l.NoNewline}
}

// hunkRows turns lines into the hunks to show. A run comes with the context
// line on each side. Runs whose context lines touch or are the same line share
// a hunk, as git joins them, and the shared line is shown once.
func hunkRows(lines []patch.Line) [][]row {
	var out [][]row
	var last *patch.Context
	for _, run := range runs(lines) {
		if formatted(run) {
			out = append(out, []row{formattingOf(run)})
			last = nil
			continue
		}
		before, after := run[0].Before, run[len(run)-1].After
		if last != nil && before != nil && before.New <= last.New+1 {
			if before.New > last.New {
				out[len(out)-1] = append(out[len(out)-1], contextRow(before))
			}
		} else {
			out = append(out, nil)
			if before != nil {
				out[len(out)-1] = append(out[len(out)-1], contextRow(before))
			}
		}
		for _, l := range run {
			out[len(out)-1] = append(out[len(out)-1], changedRow(l))
		}
		if after != nil {
			out[len(out)-1] = append(out[len(out)-1], contextRow(after))
		}
		last = after
	}
	return out
}

// writeHunk writes the line of a hunk, as git does, and then its rows. A run
// of formatting only lines is one line in place of both. A side
// with no rows has no range, and a count of 1 is left out.
func writeHunk(b *strings.Builder, rows []row, context string) {
	if rows[0].formatting != nil {
		b.WriteString(rows[0].formatting.String() + "\n")
		return
	}
	oldStart, oldCount, newStart, newCount := 0, 0, 0, 0
	for _, r := range rows {
		if r.old > 0 {
			if oldCount == 0 {
				oldStart = r.old
			}
			oldCount++
		}
		if r.new > 0 {
			if newCount == 0 {
				newStart = r.new
			}
			newCount++
		}
	}
	b.WriteString("@@")
	if oldCount > 0 {
		b.WriteString(" -" + span(oldStart, oldCount))
	}
	if newCount > 0 {
		b.WriteString(" +" + span(newStart, newCount))
	}
	b.WriteString(" @@")
	if context != "" {
		b.WriteString(" " + context)
	}
	b.WriteByte('\n')
	for _, r := range rows {
		b.WriteByte(r.sign)
		b.WriteString(text.Escape(r.text) + "\n")
		if r.noNewline {
			b.WriteString(noNewline + "\n")
		}
	}
}

func span(start, count int) string {
	if count == 1 {
		return strconv.Itoa(start)
	}
	return strconv.Itoa(start) + "," + strconv.Itoa(count)
}

const noNewline = `\ No newline at end of file`

var statusOrder = []patch.Status{patch.Modified, patch.Added, patch.Deleted, patch.Renamed, patch.ModeOnly}

// maxLookAt is the number of facts the brief lists.
const maxLookAt = 10

// SummaryText renders the brief of a change: the counts, what to look at
// first, and the aggregated facts. With all it follows with every file, symbol
// and API change. next is the hint that closes it.
func SummaryText(header, next string, c change.Change, all bool) string {
	var b strings.Builder
	if len(c.Sensitive) == 0 && len(c.Secrets) == 0 && !intro(&b, header, c, all) {
		return b.String()
	}
	b.Reset()
	b.WriteString(header + "\n")
	b.WriteString(countsLine(c) + "\n")
	if all {
		writeSkipped(&b, c)
	}
	if n, removed := deleted(c); n > 0 {
		b.WriteString("deleted: " + count(n, "file") + ", " + count(removed, "line") + " removed\n")
	}
	var facts []brief.Fact
	if c.Analyzed {
		facts = brief.Range(c)
	} else {
		facts = brief.Patch(c)
	}
	writeLookAt(&b, facts, all)
	if c.Analyzed {
		b.WriteString(apiLine(c) + "\n")
	}
	b.WriteString(testsLine(c.Tests()) + "\n")
	b.WriteString(sensitiveLine(c.Sensitive) + "\n")
	b.WriteString(secretsLine(c) + "\n")
	if c.Analyzed {
		b.WriteString(complexityLine(c.Complexity()) + "\n")
		if c.Unparsed > 0 {
			b.WriteString("unparsed: " + count(c.Unparsed, "file") + ", shown as plain hunks in diff\n")
		}
	} else {
		b.WriteString("note: symbols, API and complexity need a git range\n")
	}
	if all {
		writeAll(&b, c)
	}
	b.WriteString("next: " + next + "\n")
	return b.String()
}

func countsLine(c change.Change) string {
	out := count(len(c.Files), "file")
	if c.Analyzed {
		n := c.Symbols()
		out += ", " + count(n.Added+n.Removed+n.Modified, "symbol") + " changed (" + strconv.Itoa(n.Added) + " added, " +
			strconv.Itoa(n.Removed) + " removed, " + strconv.Itoa(n.Modified) + " modified)"
	} else {
		var added, removed int
		for _, f := range c.Files {
			added += f.Added
			removed += f.Removed
		}
		out += ", +" + strconv.Itoa(added) + " -" + strconv.Itoa(removed)
	}
	if c.Skipped.Total() > 0 {
		out += ", skipped: " + skipped(c.Skipped)
	}
	return out
}

// deleted counts the files removed as a whole and their lines.
func deleted(c change.Change) (files, lines int) {
	for _, f := range c.Files {
		if f.Status == patch.Deleted {
			files++
			lines += f.Removed
		}
	}
	return files, lines
}

func writeLookAt(b *strings.Builder, facts []brief.Fact, all bool) {
	if len(facts) == 0 {
		b.WriteString("look at: nothing flagged\n")
		return
	}
	b.WriteString("look at:\n")
	shown := facts
	if !all && len(shown) > maxLookAt {
		shown = shown[:maxLookAt]
	}
	var pathW, symW int
	var hasSymbol bool
	for _, f := range shown {
		hasSymbol = hasSymbol || symbol(f) != ""
		pathW = columnWidth(pathW, place(f))
		symW = columnWidth(symW, text.Escape(symbol(f)))
	}
	for _, f := range shown {
		row := "  " + pad(place(f), pathW) + "  "
		if hasSymbol {
			row += pad(text.Escape(symbol(f)), symW) + "  "
		}
		b.WriteString(row + text.Escape(f.Detail) + "\n")
	}
	if more := len(facts) - len(shown); more > 0 {
		b.WriteString("  +" + strconv.Itoa(more) + " more, use --all\n")
	}
}

// place is the path of a fact, with the line for a credential.
func place(f brief.Fact) string {
	if f.Kind == brief.Secret {
		return text.Escape(f.Path) + ":" + strconv.Itoa(f.Line)
	}
	return text.Escape(f.Path)
}

// symbol is the symbol column of a fact, which a credential fills with its
// kind.
func symbol(f brief.Fact) string {
	if f.Kind == brief.Secret {
		return string(brief.Secret)
	}
	return f.Symbol
}

// maxColumn is the widest a cell may make its column. A longer cell is written
// in full and does not widen the column for the others.
const maxColumn = 40

func columnWidth(w int, cell string) int {
	if len(cell) > maxColumn {
		return w
	}
	return max(w, len(cell))
}

func pad(s string, w int) string {
	return s + strings.Repeat(" ", max(0, w-len(s)))
}

func apiCounts(c change.Change) (added, removed, changed int) {
	for _, f := range c.Files {
		for _, a := range f.API {
			switch a.Status {
			case change.SymbolAdded:
				added++
			case change.SymbolRemoved:
				removed++
			default:
				changed++
			}
		}
	}
	return added, removed, changed
}

func apiLine(c change.Change) string {
	added, removed, changed := apiCounts(c)
	if added+removed+changed == 0 {
		return "api: no changes"
	}
	return "api: " + strconv.Itoa(added) + " added, " + strconv.Itoa(removed) + " removed, " + strconv.Itoa(changed) + " signature changed"
}

// sensitiveLine counts the sensitive files and, per kind, how many have it. A
// file of two kinds is in both counts.
func sensitiveLine(files []change.SensitiveFile) string {
	if len(files) == 0 {
		return "sensitive: none"
	}
	return "sensitive: " + sensitiveCounts(files)
}

func sensitiveCounts(files []change.SensitiveFile) string {
	var parts []string
	for _, k := range change.Kinds {
		n := 0
		for _, f := range files {
			if slices.Contains(f.Kinds, k) {
				n++
			}
		}
		if n > 0 {
			parts = append(parts, strconv.Itoa(n)+" "+string(k))
		}
	}
	return count(len(files), "file") + " (" + strings.Join(parts, ", ") + ")"
}

// secretsLine counts the credentials found, and per detector how many.
func secretsLine(c change.Change) string {
	if len(c.Secrets)+c.SecretsUnlisted == 0 {
		return "secrets: none"
	}
	return "secrets: " + secretsCounts(c)
}

func secretsCounts(c change.Change) string {
	total := len(c.Secrets) + c.SecretsUnlisted
	var parts []string
	for _, name := range secret.Names() {
		n := 0
		for _, s := range c.Secrets {
			if s.Detector == name {
				n++
			}
		}
		if n > 0 {
			parts = append(parts, strconv.Itoa(n)+" "+name)
		}
	}
	out := strconv.Itoa(total) + " (" + strings.Join(parts, ", ") + ")"
	if c.SecretsUnlisted > 0 {
		out += ", " + strconv.Itoa(c.SecretsUnlisted) + " not counted by detector"
	}
	return out
}

func complexityLine(t change.ComplexityTotals) string {
	var parts []string
	if t.Functions > 0 {
		parts = append(parts, count(t.Functions, "function")+" changed",
			"cyclomatic +"+strconv.Itoa(t.Up)+" -"+strconv.Itoa(t.Down), "max nesting "+strconv.Itoa(t.MaxNesting))
	} else {
		parts = append(parts, "no functions changed")
	}
	if t.Unmeasured > 0 {
		parts = append(parts, strconv.Itoa(t.Unmeasured)+" unmeasured")
	}
	return "complexity: " + strings.Join(parts, ", ")
}

// cyclomaticNote is the cyclomatic complexity of a function for its header in
// the diff, when it changed.
func cyclomaticNote(c *change.Complexity) string {
	if c == nil || !c.Changed(complexity.Cyclomatic) || c.After == nil {
		return ""
	}
	if c.Before == nil {
		return "  cyclomatic " + strconv.Itoa(c.After.Cyclomatic)
	}
	return "  cyclomatic " + strconv.Itoa(c.Before.Cyclomatic) + " -> " + strconv.Itoa(c.After.Cyclomatic)
}

func writeComplexity(b *strings.Builder, c change.Change) {
	t := c.Complexity()
	b.WriteString("complexity: " + count(t.Functions+t.Unmeasured, "function") + " changed (")
	for i, mode := range complexity.Modes {
		th := complexity.Thresholds[mode]
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString(string(mode) + " warn " + strconv.Itoa(th.Warn) + ", max " + strconv.Itoa(th.Max))
	}
	b.WriteString(")\n")
	for _, f := range c.Files {
		for _, s := range f.Symbols {
			if s.Complexity == nil {
				continue
			}
			b.WriteString("  " + s.Status + " " + s.Kind + " " + text.Escape(f.Path) + ":" + strconv.Itoa(s.Start) + " " +
				text.Escape(s.Label()) + "  " + measures(*s.Complexity) + "\n")
		}
	}
}

// measures lists both modes of a function, before and after.
func measures(c change.Complexity) string {
	if c.Unmeasured {
		return "unmeasured"
	}
	var parts []string
	for _, mode := range complexity.Modes {
		part := string(mode) + " "
		switch {
		case c.Before == nil:
			part += strconv.Itoa(c.After.Value(mode))
		case c.After == nil:
			part += strconv.Itoa(c.Before.Value(mode))
		default:
			part += strconv.Itoa(c.Before.Value(mode)) + " -> " + strconv.Itoa(c.After.Value(mode))
		}
		parts = append(parts, part)
	}
	out := strings.Join(parts, ", ")
	switch {
	case c.Before == nil:
		out += " (added)"
	case c.After == nil:
		out += " (removed)"
	}
	return out
}

func testsLine(t change.Tests) string { return "tests: " + testsCounts(t) }

func testsCounts(t change.Tests) string {
	files := count(t.TestFiles-t.Deleted, "test file")
	deleted := ""
	if t.Deleted > 0 {
		deleted = ", " + strconv.Itoa(t.Deleted) + " deleted"
	}
	switch {
	case t.Alongside:
		if deleted != "" {
			deleted += ","
		}
		return files + " changed" + deleted + " alongside " + count(t.OtherFiles, "other file")
	case t.TestFiles > 0:
		return "only test files changed (" + files + deleted + ")"
	}
	return "no test file changed (" + count(t.OtherFiles, "other file") + ")"
}

// writeAll lists every file by status, and for a range every symbol and API
// change.
func writeAll(b *strings.Builder, c change.Change) {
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
			if note := modeNote(f.File); note != "" {
				b.WriteString(" (" + note + ")")
			}
			if f.Added+f.Removed > 0 {
				b.WriteString(" +" + strconv.Itoa(f.Added) + " -" + strconv.Itoa(f.Removed))
			}
			b.WriteByte('\n')
		}
	}
	writeSecrets(b, c)
	if c.Analyzed {
		writeSymbols(b, c)
		writeAPI(b, c)
		writeComplexity(b, c)
		writeDependencies(b, c)
		writeWorkflows(b, c)
	}
}

// writeSecrets lists every credential found, one per line.
func writeSecrets(b *strings.Builder, c change.Change) {
	if len(c.Secrets) == 0 {
		return
	}
	shown := c.Secrets[:min(len(c.Secrets), maxDependencyLines)]
	var placeW int
	for _, s := range shown {
		placeW = max(placeW, len(text.Escape(s.Path))+1+len(strconv.Itoa(s.Line)))
	}
	b.WriteString("secrets:\n")
	for _, s := range shown {
		b.WriteString("  " + pad(text.Escape(s.Path)+":"+strconv.Itoa(s.Line), placeW) + "  " + brief.SecretDetail(s) + "\n")
	}
	if more := len(c.Secrets) + c.SecretsUnlisted - len(shown); more > 0 {
		b.WriteString("  +" + strconv.Itoa(more) + " more, see --json\n")
	}
}

// maxDependencyLines bounds the changes listed for one manifest.
const maxDependencyLines = 500

// writeDependencies lists the dependency changes of every manifest, one per
// line, in the order of the manifest: scope, then name.
func writeDependencies(b *strings.Builder, c change.Change) {
	for _, s := range c.Sensitive {
		if len(s.Dependencies) == 0 {
			continue
		}
		var scopeW, nameW int
		for _, d := range s.Dependencies[:min(len(s.Dependencies), maxDependencyLines)] {
			scopeW, nameW = max(scopeW, len(text.Escape(scopeText(d)))), max(nameW, len(text.Escape(d.Name)))
		}
		b.WriteString("dependencies: " + text.Escape(s.Path) + "\n")
		for i, d := range s.Dependencies {
			if i == maxDependencyLines {
				b.WriteString("  +" + strconv.Itoa(len(s.Dependencies)-i) + " more, see --json\n")
				break
			}
			b.WriteString("  " + pad(text.Escape(scopeText(d)), scopeW) + "  " + pad(text.Escape(d.Name), nameW) + "  " + dependencyText(d) + "\n")
		}
	}
}

// writeWorkflows lists every finding of every workflow and action file, one
// per line in the order of the file, with its line and place.
func writeWorkflows(b *strings.Builder, c change.Change) {
	for _, s := range c.Sensitive {
		if len(s.Workflow) == 0 {
			continue
		}
		shown := s.Workflow[:min(len(s.Workflow), maxDependencyLines)]
		var lineW, placeW int
		for _, w := range shown {
			lineW, placeW = max(lineW, len(strconv.Itoa(w.Line))), max(placeW, len(text.Escape(brief.WorkflowPlace(s.Path, w))))
		}
		b.WriteString("workflow: " + text.Escape(s.Path) + "\n")
		for _, w := range shown {
			line := ""
			if w.Line > 0 {
				line = strconv.Itoa(w.Line)
			}
			b.WriteString("  " + strings.Repeat(" ", lineW-len(line)) + line + "  " + pad(text.Escape(brief.WorkflowPlace(s.Path, w)), placeW) + "  " + text.Escape(w.Detail) + "\n")
		}
		if more := len(s.Workflow) - len(shown); more > 0 {
			b.WriteString("  +" + strconv.Itoa(more) + " more, see --json\n")
		}
	}
}

func scopeText(d change.DependencyChange) string {
	if d.Change == change.DependencyMoved {
		return d.FromScope + " -> " + d.Scope
	}
	return d.Scope
}

// dependencyText is the change of a dependency: "added 1.0", "removed 1.0" or
// "1.0 -> 2.0", and its source when it is not a registry.
func dependencyText(d change.DependencyChange) string {
	var out string
	switch d.Change {
	case change.DependencyAdded:
		out = "added " + d.To
	case change.DependencyRemoved:
		out = "removed " + d.From
	case change.DependencyMoved:
		out = "moved " + d.To
		if d.From != d.To {
			out = "moved " + d.From + " -> " + d.To
		}
	default:
		out = d.From + " -> " + d.To
	}
	out = text.Escape(text.Clip(out, maxSpecText))
	if d.Integrity {
		out = text.Escape(text.Clip(d.To, maxSpecText)) + " (integrity changed)"
	}
	if d.Source != "" {
		out += " (" + d.Source + " source"
		if d.Origin != "" {
			out += ": " + text.Escape(text.Clip(d.Origin, maxSpecText))
		}
		out += ")"
	}
	return out
}

// maxSpecText bounds the version or spec text of one dependency line.
const maxSpecText = 200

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

// intro writes the header and the skipped counts, with the skipped files when
// list is set. It reports whether any file is left to show.
func intro(b *strings.Builder, header string, c change.Change, list bool) bool {
	b.WriteString(header + "\n")
	if len(c.Files) == 0 && c.Skipped.Total() == 0 {
		b.WriteString("no changes\n")
		return false
	}
	b.WriteString("skipped: " + skipped(c.Skipped) + "\n")
	if list {
		writeSkipped(b, c)
	}
	if len(c.Files) == 0 {
		b.WriteString("no reviewable files\n")
		return false
	}
	return true
}

// writeSkipped lists the skipped files. A binary file has no line counts.
func writeSkipped(b *strings.Builder, c change.Change) {
	for _, f := range c.SkippedFiles {
		b.WriteString("  " + text.Escape(f.Path) + "  " + f.Reason)
		if f.Added+f.Removed > 0 {
			b.WriteString(", +" + strconv.Itoa(f.Added) + " -" + strconv.Itoa(f.Removed))
		}
		b.WriteByte('\n')
	}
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

func label(f patch.File) string {
	note := modeNote(f)
	switch {
	case note == "":
		return path(f) + " (" + string(f.Status) + ")"
	case f.Status == patch.ModeOnly:
		return path(f) + " (" + note + ")"
	}
	return path(f) + " (" + string(f.Status) + ", " + note + ")"
}

// modeNote is what the mode of a file adds to its status: the kind of an added
// file that is not a regular one, and both modes of a mode change.
func modeNote(f patch.File) string {
	switch {
	case f.Status == patch.Added && f.NewMode == patch.ExecMode:
		return "executable"
	case f.Status == patch.Added && f.NewMode == patch.LinkMode:
		return "symlink"
	case f.Status == patch.Added || f.Status == patch.Deleted || f.OldMode == "" || f.NewMode == "" || f.OldMode == f.NewMode:
		return ""
	}
	return "mode " + f.OldMode + " -> " + f.NewMode
}

func count(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return strconv.Itoa(n) + " " + noun + "s"
}
