// Package brief ranks the facts of a change that a reviewer looks at first.
// The ranking is deterministic: facts order by kind, then by size for kinds
// that have one, then by path and line.
package brief

import (
	"cmp"
	"fmt"
	"path"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/scoutbin/review/internal/change"
	"github.com/scoutbin/review/internal/complexity"
	"github.com/scoutbin/review/internal/patch"
	"github.com/scoutbin/review/internal/text"
	"github.com/scoutbin/review/internal/workflow"
	"github.com/scoutbin/syntax/lang"
)

// Kind is the type of a fact. The ranks leave room between kinds.
type Kind string

// Kinds of fact, from the one a reviewer reads first.
const (
	Secret        Kind = "secret"
	Untracked     Kind = "untracked"
	Sensitive     Kind = "sensitive"
	Dependency    Kind = "dependency"
	Workflow      Kind = "workflow"
	APIRemoved    Kind = "api-removed"
	APIChanged    Kind = "api-changed"
	APIAdded      Kind = "api-added"
	Complexity    Kind = "complexity"
	Untested      Kind = "untested"
	Unparsed      Kind = "unparsed"
	LargeFunction Kind = "large-function"
	LargeFile     Kind = "large-file"
)

var rank = map[Kind]int{
	Secret: 4, Untracked: 5, Sensitive: 6, Dependency: 6, Workflow: 6, APIRemoved: 10, APIChanged: 20, APIAdded: 30,
	Untested: 50, Unparsed: 60, LargeFunction: 70, LargeFile: 80,
}

// Complexity facts rank on both sides of the added API: a function at or over
// max before it, any other after it. Those of test files rank last.
const (
	rankComplexityMax  = 25
	rankComplexityWarn = 40
	rankComplexityTest = 90
)

func rankOf(f Fact) int {
	if f.Kind != Complexity {
		return rank[f.Kind]
	}
	if change.IsTest(f.Path) {
		return rankComplexityTest
	}
	if f.Level == complexity.Max {
		return rankComplexityMax
	}
	return rankComplexityWarn
}

// maxNotable bounds the notable dependency changes of one manifest, the
// findings of one workflow and the credentials of one file that the brief
// lists, so a file that adds many does not push out other facts.
const maxNotable = 5

// maxLargest bounds the largest files and the largest functions of a patch.
const maxLargest = 5

// Fact is one thing to look at. Line and Symbol are empty when the fact has no
// single place. SymbolParts and DetailParts hold Symbol and Detail in pieces,
// with the values of the change set apart from the wording of review. Size
// orders the facts of a kind that is ranked by it. Level is the highest level a
// complexity fact stands at after the change. OldSide is set when Line, or the
// file of a fact without one, is of the old side: a removed API or a deleted
// file. OldPath is where a renamed file stood.
type Fact struct {
	Kind        Kind
	Path        string
	OldPath     string
	Line        int
	OldSide     bool
	Symbol      string
	SymbolParts change.Parts
	Detail      string
	DetailParts change.Parts
	Size        int
	Level       complexity.Level
}

// settle makes the text of a fact the join of its parts. A fact given as text
// alone gets it as one part of wording.
func (f *Fact) settle() {
	f.SymbolParts = settled(f.SymbolParts, f.Symbol)
	f.DetailParts = settled(f.DetailParts, f.Detail)
	f.Symbol, f.Detail = f.SymbolParts.String(), f.DetailParts.String()
}

func settled(parts change.Parts, text string) change.Parts {
	if parts == nil {
		return change.Parts{}.Plain(text)
	}
	return parts
}

// Range returns the ranked facts of a change read from a repository. Files
// deleted as a whole are left out, as they count in aggregate. A sensitive
// file is listed once, as sensitive, not again as unparsed.
func Range(c change.Change) []Fact {
	var facts []Fact
	isSensitive := map[string]bool{}
	for _, s := range c.Sensitive {
		isSensitive[s.Path] = true
	}
	for _, f := range c.Files {
		if f.Status == patch.Deleted {
			continue
		}
		if f.Untracked {
			facts = append(facts, Fact{Kind: Untracked, Path: f.Path, Detail: "untracked, not in git"})
		}
		for _, a := range f.API {
			facts = append(facts, apiFact(f.OldPath, a))
		}
		for _, sym := range f.Symbols {
			if fact, ok := complexityFact(f.Path, sym); ok {
				facts = append(facts, fact)
			}
		}
		if size, formatting := changedSize(f); c.Analyzed && !f.Parsed && size > 0 && !isSensitive[f.Path] {
			facts = append(facts, Fact{Kind: Unparsed, Path: f.Path, Size: size,
				Detail: changedDetail(f, formatting) + ", not parsed"})
		}
	}
	facts = append(facts, untested(c)...)
	facts = append(facts, sensitive(c)...)
	facts = append(facts, secrets(c)...)
	return sorted(facts)
}

// Patch returns the ranked facts of a patch, which has no sources: packages
// without a changed test, the functions git names in the hunk headers with the
// most changed lines, and the files with the most. A file that already shows
// through one of those functions is not listed again.
func Patch(c change.Change) []Fact {
	facts := append(untested(c), sensitive(c)...)
	facts = append(facts, secrets(c)...)
	var files, funcs []Fact
	type key struct{ path, fn string }
	sizes := map[key]int{}
	for _, f := range c.Files {
		if f.Status == patch.Deleted {
			continue
		}
		size, formatting := changedSize(f)
		if size == 0 {
			continue
		}
		files = append(files, Fact{Kind: LargeFile, Path: f.Path, Size: size,
			Detail: changedDetail(f, formatting)})
		for _, h := range f.Hunks {
			if fn := strings.TrimSpace(h.Context); fn != "" {
				sizes[key{f.Path, fn}] += len(h.Lines)
			}
		}
	}
	for k, n := range sizes {
		funcs = append(funcs, Fact{Kind: LargeFunction, Path: k.path, SymbolParts: change.Parts{}.Value(k.fn), Size: n,
			Detail: lines(n) + " changed"})
	}
	funcs = sorted(funcs)
	funcs = funcs[:min(len(funcs), maxLargest)]
	shown := map[string]bool{}
	for _, f := range funcs {
		shown[f.Path] = true
	}
	files = slices.DeleteFunc(files, func(f Fact) bool { return shown[f.Path] })
	files = sorted(files)
	facts = append(facts, files[:min(len(files), maxLargest)]...)
	facts = append(facts, funcs...)
	return sorted(facts)
}

// sensitive lists the files of c that are sensitive, deleted ones included,
// each followed by the notable dependency changes of a manifest or lockfile,
// the findings of a workflow and the note of a lockfile that changed alone.
func sensitive(c change.Change) []Fact {
	var facts []Fact
	for _, s := range c.Sensitive {
		listed, unlisted := notable(s)
		if s.WorkflowState == change.ManifestParsed {
			listed, unlisted = workflowFacts(s)
		}
		detail := sensitiveDetail(s)
		if unlisted > 0 {
			detail = detail.Plain(", " + strconv.Itoa(unlisted) + " notable not listed")
		}
		facts = append(facts, Fact{Kind: Sensitive, Path: s.Path, OldPath: s.OldPath, OldSide: s.Status == patch.Deleted, DetailParts: detail})
		if s.LockfileOnly {
			facts = append(facts, Fact{Kind: Dependency, Path: s.Path, Detail: "lockfile changed without a manifest change"})
		}
		facts = append(facts, listed...)
	}
	return facts
}

// secrets lists the credentials of c, the first maxNotable of each file. A file
// with more adds the count to its first fact.
func secrets(c change.Change) []Fact {
	var facts []Fact
	for i := 0; i < len(c.Secrets); {
		j := i
		for j < len(c.Secrets) && c.Secrets[j].Path == c.Secrets[i].Path {
			j++
		}
		for k, s := range c.Secrets[i:min(j, i+maxNotable)] {
			f := Fact{Kind: Secret, Path: s.Path, Line: s.Line, DetailParts: secretParts(s)}
			if k == 0 && j-i > maxNotable {
				f.DetailParts = f.DetailParts.Plain(", " + strconv.Itoa(j-i-maxNotable) + " not listed")
			}
			facts = append(facts, f)
		}
		i = j
	}
	return facts
}

// SecretDetail names the detector of a credential, then the prefix and the
// length that its format fixes, and whether the file is a test file. It never
// has the credential.
func SecretDetail(s change.Secret) string { return secretParts(s).String() }

func secretParts(s change.Secret) change.Parts {
	detail := change.Parts{}.Plain(s.Detector + " (").Value(s.Prefix).Plain("...")
	if s.Size > 0 {
		detail = detail.Plain(", " + strconv.Itoa(s.Size) + " chars")
	}
	detail = detail.Plain(")")
	if s.Test {
		detail = detail.Plain(", in a test file")
	}
	return detail
}

// notable lists the changes of a manifest or lockfile that are not plain
// registry dependencies: other sources, replaces, overrides, install scripts
// and checksums that changed under one version, which come first. It lists the
// first maxNotable and counts the rest.
func notable(s change.SensitiveFile) (listed []Fact, unlisted int) {
	var picks []change.DependencyChange
	for _, d := range s.Dependencies {
		if d.Notable() {
			picks = append(picks, d)
		}
	}
	slices.SortStableFunc(picks, func(a, b change.DependencyChange) int {
		switch {
		case a.Integrity == b.Integrity:
			return 0
		case a.Integrity:
			return -1
		}
		return 1
	})
	for _, d := range picks {
		if len(listed) == maxNotable {
			unlisted++
			continue
		}
		listed = append(listed, Fact{Kind: Dependency, Path: s.Path, Symbol: d.Name, SymbolParts: change.Parts{}.Value(d.Name), DetailParts: notableDetail(d)})
	}
	return listed, unlisted
}

// workflowFacts lists the notable findings of a workflow or action file, the
// first maxNotable of them in the order of their lines, and counts the rest.
func workflowFacts(s change.SensitiveFile) (listed []Fact, unlisted int) {
	for _, w := range s.Workflow {
		switch {
		case !w.Notable:
		case len(listed) == maxNotable:
			unlisted++
		default:
			listed = append(listed, Fact{Kind: Workflow, Path: s.Path, Line: w.Line, SymbolParts: workflowPlace(s.Path, w), Detail: w.Detail, DetailParts: w.Parts})
		}
	}
	return listed, unlisted
}

// WorkflowPlace says where a finding stands: its job, else the workflow or the
// action file.
func WorkflowPlace(p string, w change.WorkflowFinding) string { return workflowPlace(p, w).String() }

func workflowPlace(p string, w change.WorkflowFinding) change.Parts {
	switch {
	case w.Job != "":
		return change.Parts{}.Plain("job ").Value(w.Job)
	case workflow.IsAction(p):
		return change.Parts{}.Plain("action")
	}
	return change.Parts{}.Plain("workflow")
}

// workflowSummary counts the notable findings of a workflow or action file.
func workflowSummary(s change.SensitiveFile) string {
	var n int
	for _, w := range s.Workflow {
		if w.Notable {
			n++
		}
	}
	switch n {
	case 0:
		return "no findings"
	case 1:
		return "1 finding"
	}
	return strconv.Itoa(n) + " findings"
}

// notableDetail names what kind of entry changed and how: "install script
// added: node build.js", "dependencies, git source changed: 1.0.0 -> github:x/y",
// "locked, integrity changed, same version: 1.2.3". A source that points
// somewhere ends the line with where.
func notableDetail(d change.DependencyChange) change.Parts {
	what := change.Parts{}.Value(d.Scope)
	if d.Change == change.DependencyMoved {
		what = change.Parts{}.Value(d.FromScope).Plain(" -> ").Value(d.Scope)
	}
	switch {
	case d.Scope == "script":
		what = change.Parts{}.Plain("install script")
	case d.Integrity:
		return origin(what.Plain(", integrity changed, same version: ").Value(text.Clip(d.To, maxSpec)), d)
	case d.Source != "":
		what = what.Plain(", ").Value(d.Source).Plain(" source")
	}
	what = what.Plain(" " + d.Change + ": ")
	switch d.Change {
	case change.DependencyAdded:
		return origin(what.Value(text.Clip(d.To, maxSpec)), d)
	case change.DependencyRemoved:
		return origin(what.Value(text.Clip(d.From, maxSpec)), d)
	case change.DependencyMoved:
		if d.From == d.To {
			return what.Value(text.Clip(d.To, maxSpec))
		}
	}
	return origin(what.Value(text.Clip(d.From, maxSpec)).Plain(" -> ").Value(text.Clip(d.To, maxSpec)), d)
}

func origin(p change.Parts, d change.DependencyChange) change.Parts {
	if d.Origin == "" {
		return p
	}
	return p.Plain(" (").Value(text.Clip(d.Origin, maxSpec)).Plain(")")
}

// maxSpec bounds a version or spec in a fact, which a reader scans in a line.
const maxSpec = 60

// dependencySummary counts the changes of a manifest or lockfile, as in "2
// added, 1 removed, 3 changed". The hashes of go.mod files in go.sum count
// apart, and a lockfile that was not parsed says why.
func dependencySummary(s change.SensitiveFile) change.Parts {
	if s.Manifest == change.ManifestNotParsed {
		if s.Reason != "" {
			return change.Parts{}.Plain("not parsed: ").Value(s.Reason)
		}
		return change.Parts{}.Plain("not parsed")
	}
	var n [4]int
	var goMod int
	for _, d := range s.Dependencies {
		switch {
		case d.Scope == "go.mod":
			goMod++
		case d.Change == change.DependencyAdded:
			n[0]++
		case d.Change == change.DependencyRemoved:
			n[1]++
		case d.Change == change.DependencyMoved:
			n[3]++
		default:
			n[2]++
		}
	}
	var parts []string
	for i, word := range []string{"added", "removed", "changed", "moved"} {
		if n[i] > 0 {
			parts = append(parts, strconv.Itoa(n[i])+" "+word)
		}
	}
	if goMod == 1 {
		parts = append(parts, "1 go.mod line")
	} else if goMod > 1 {
		parts = append(parts, strconv.Itoa(goMod)+" go.mod lines")
	}
	if len(parts) == 0 {
		return change.Parts{}.Plain("no dependency changes")
	}
	return change.Parts{}.Plain(strings.Join(parts, ", "))
}

// sensitiveDetail is one clause for each kind of a file, then what happened to
// it. A change of mode alone has no status to add. A link and a submodule
// report changed and removed where other files report modified and deleted.
func sensitiveDetail(s change.SensitiveFile) change.Parts {
	var detail change.Parts
	clause := func(p change.Parts) {
		if len(detail) > 0 {
			detail = detail.Plain(", ")
		}
		detail = append(detail, p...)
	}
	status := string(s.Status)
	if s.Status == patch.Binary {
		status = string(patch.Modified)
	}
	for _, k := range s.Kinds {
		switch k {
		case change.Mode:
			if s.OldMode == "" {
				clause(change.Parts{}.Plain("executable"))
			} else {
				clause(change.Parts{}.Plain("mode ").Value(s.OldMode).Plain(" -> ").Value(s.NewMode))
			}
		case change.Symlink, change.Submodule:
			clause(change.Parts{}.Plain(string(k)))
			switch s.Status {
			case patch.Modified:
				status = "changed"
			case patch.Deleted:
				status = "removed"
			}
		default:
			clause(change.Parts{}.Plain(string(k) + " file"))
		}
	}
	if s.Status != patch.ModeOnly {
		clause(change.Parts{}.Plain(status))
	}
	switch {
	case s.Manifest != "":
		detail = append(detail.Plain(": "), dependencySummary(s)...)
	case s.WorkflowState == change.ManifestParsed:
		detail = detail.Plain(": " + workflowSummary(s))
	case s.WorkflowState == change.ManifestNotParsed:
		detail = detail.Plain(": not parsed: ").Value(s.Reason)
	}
	return detail
}

func apiFact(oldPath string, a change.API) Fact {
	f := Fact{Path: a.Path, Line: a.Line, SymbolParts: change.Parts{}.Plain(a.Kind + " ").Value(qualified(a.Container, a.Name))}
	switch a.Status {
	case change.SymbolRemoved:
		f.Kind, f.Detail, f.OldSide, f.OldPath = APIRemoved, "exported, removed", true, oldPath
	case change.SymbolAdded:
		f.Kind, f.Detail = APIAdded, "exported, added"
	default:
		f.Kind, f.Detail = APIChanged, "exported signature changed"
	}
	return f
}

// complexityFact is the fact of a changed function that stands at or over warn
// after the change and crossed a level or grew in a mode, or of one that fell
// below a level. An added function at or over warn counts as grown. A function
// is one fact, with a clause for each mode. Size is the value after the change
// in the mode that stands highest.
func complexityFact(file string, s change.Symbol) (Fact, bool) {
	c := s.Complexity
	if c == nil || c.Unmeasured || c.After == nil {
		return Fact{}, false
	}
	var clauses []string
	level, size := complexity.Below, 0
	for _, mode := range complexity.Modes {
		t := complexity.Thresholds[mode]
		after := c.After.Value(mode)
		la := complexity.LevelOf(mode, after)
		if c.Before == nil {
			if la == complexity.Below {
				continue
			}
			clauses = append(clauses, fmt.Sprintf("%s %d, added, at or over %s (%d)", mode, after, la, t.At(la)))
		} else {
			before := c.Before.Value(mode)
			lb := complexity.LevelOf(mode, before)
			switch {
			case la > lb:
				clauses = append(clauses, fmt.Sprintf("%s %d -> %d, crossed %s (%d)", mode, before, after, la, t.At(la)))
			case la < lb:
				clauses = append(clauses, fmt.Sprintf("%s %d -> %d, below %s (%d)", mode, before, after, la+1, t.At(la+1)))
			case la > complexity.Below && after > before:
				clauses = append(clauses, fmt.Sprintf("%s %d -> %d, over %s (%d)", mode, before, after, la, t.At(la)))
			default:
				continue
			}
		}
		if la > level || la == level && after > size {
			level, size = la, after
		}
	}
	if len(clauses) == 0 {
		return Fact{}, false
	}
	return Fact{Kind: Complexity, Path: file, Line: s.Start, SymbolParts: change.Parts{}.Plain(s.Kind + " ").Value(qualified(s.Container, s.Name)),
		Detail: strings.Join(clauses, "; "), Size: size, Level: level}, true
}

func qualified(container, name string) string {
	if container == "" {
		return name
	}
	return container + "." + name
}

// untested lists the directories with a changed code file and no changed test
// that covers them. A test covers a directory by its path or by an import. The
// directories of examples are left out.
func untested(c change.Change) []Fact {
	var tests []string
	var imported change.Imported
	dirs := map[string]bool{}
	for _, f := range c.Files {
		if f.Status == patch.Deleted {
			continue
		}
		if _, ok := lang.Detect(f.Path, nil); !ok {
			continue
		}
		if change.IsTest(f.Path) {
			tests = append(tests, f.Path)
			imported.Add(f.Path, f.Imports)
		} else if dir := path.Dir(f.Path); !example(dir) {
			dirs[dir] = true
		}
	}
	covered := change.Tested(tests)
	var facts []Fact
	for dir := range dirs {
		if !covered(dir) && !imported.Covers(dir) {
			facts = append(facts, Fact{Kind: Untested, Path: dir + "/", Detail: "code changed, no test changed"})
		}
	}
	return facts
}

func example(dir string) bool {
	return slices.ContainsFunc(strings.Split(dir, "/"), func(s string) bool { return s == "example" || s == "examples" })
}

func sorted(facts []Fact) []Fact {
	for i := range facts {
		facts[i].settle()
	}
	slices.SortFunc(facts, func(a, b Fact) int {
		return cmp.Or(cmp.Compare(rankOf(a), rankOf(b)), cmp.Compare(b.Size, a.Size),
			cmp.Compare(a.Path, b.Path), cmp.Compare(a.Line, b.Line), cmp.Compare(a.Symbol, b.Symbol), cmp.Compare(a.Detail, b.Detail))
	})
	return facts
}

// changedSize returns the changed lines of f that are not formatting only,
// and the number of lines that are.
func changedSize(f change.File) (size, formatting int) {
	formatting = formattingOnly(f.Path, f.Hunks)
	return f.Added + f.Removed - formatting, formatting
}

func changedDetail(f change.File, formatting int) string {
	d := lines(f.Added+f.Removed) + " changed"
	if formatting > 0 {
		d += ", " + strconv.Itoa(formatting) + " formatting only"
	}
	return d
}

// formattingOnly counts the changed lines that cancel against a line of the
// same run with the same key: all of a run whose keys read the same joined,
// else the removed and added lines with equal keys one to one. A run of only
// removed or only added lines has its blank lines counted.
func formattingOnly(file string, hunks []patch.Hunk) int {
	md := isMarkdown(file)
	n := 0
	for _, h := range hunks {
		for i := 0; i < len(h.Lines); {
			j := i + 1
			for j < len(h.Lines) && !h.Lines[j].Start {
				j++
			}
			n += runFormatting(h.Lines[i:j], md)
			i = j
		}
	}
	return n
}

func runFormatting(run []patch.Line, md bool) int {
	var removed, added []string
	var rj, aj strings.Builder
	for _, l := range run {
		k := lineKey(l.Text, md)
		if l.Added {
			added = append(added, k)
			aj.WriteString(k)
		} else {
			removed = append(removed, k)
			rj.WriteString(k)
		}
	}
	if len(removed) == 0 || len(added) == 0 {
		n := 0
		for _, k := range append(removed, added...) {
			if k == "" {
				n++
			}
		}
		return n
	}
	if rj.String() == aj.String() {
		return len(run)
	}
	pending := map[string]int{}
	for _, k := range removed {
		pending[k]++
	}
	n := 0
	for _, k := range added {
		if pending[k] > 0 {
			pending[k]--
			n += 2
		}
	}
	return n
}

// lineKey is a line without whitespace. In Markdown a table separator row
// also has each run of hyphens collapsed, so its alignment colons still count.
func lineKey(s string, md bool) string {
	var b strings.Builder
	for _, r := range s {
		if !unicode.IsSpace(r) {
			b.WriteRune(r)
		}
	}
	k := b.String()
	if !md || !strings.Contains(k, "-") || !strings.Contains(k, "|") || strings.Trim(k, "|:-") != "" {
		return k
	}
	b.Reset()
	for i := 0; i < len(k); i++ {
		if k[i] != '-' || i == 0 || k[i-1] != '-' {
			b.WriteByte(k[i])
		}
	}
	return b.String()
}

func isMarkdown(file string) bool {
	switch strings.ToLower(path.Ext(file)) {
	case ".md", ".markdown", ".mdx":
		return true
	}
	return false
}

func lines(n int) string {
	if n == 1 {
		return "1 line"
	}
	return strconv.Itoa(n) + " lines"
}
