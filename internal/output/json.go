// Package output renders a change as text and as JSON.
package output

import (
	"bytes"
	"encoding/json"

	"github.com/scoutbin/review/internal/brief"
	"github.com/scoutbin/review/internal/change"
	"github.com/scoutbin/review/internal/complexity"
	"github.com/scoutbin/review/internal/patch"
)

// Schema names the JSON format.
const Schema = "review/1"

// Error codes of an error document.
const (
	CodeUsage    = "usage"
	CodeInput    = "input"
	CodeInternal = "internal"
	CodeRepo     = "repo"
	CodeRange    = "range"
	CodeGit      = "git"
)

// Source says where a change came from.
type Source struct {
	Source string `json:"source"`
}

// Stdin is the source of a patch read from stdin.
var Stdin = Source{Source: "stdin"}

// Range is the source of a change read from a repository. Base and Head are
// full SHAs where a side is a commit, and empty otherwise.
type Range struct {
	Scope       string `json:"scope"`
	Base        string `json:"base"`
	Head        string `json:"head"`
	WorkingTree bool   `json:"workingTree"`
}

// Header is the first line of the text output.
func (r Range) Header() string {
	base, head := short(r.Base), short(r.Head)
	since := "base " + base
	if r.Base == "" {
		since = "no commits yet"
	}
	switch r.Scope {
	case "branch":
		return "review " + base + "..working tree (base " + base + ", head " + head + " + uncommitted)"
	case "uncommitted":
		return "review HEAD..working tree (uncommitted, " + since + ")"
	case "staged":
		return "review HEAD..index (staged, " + since + ")"
	case "unstaged":
		return "review index..working tree (unstaged)"
	}
	return "review " + base + ".." + head
}

func short(sha string) string { return sha[:min(len(sha), 7)] }

type document struct {
	Schema  string         `json:"schema"`
	Command string         `json:"command"`
	Range   any            `json:"range"`
	Skipped change.Skipped `json:"skipped"`
	Files   []skippedFile  `json:"skippedFiles"`
	Results any            `json:"results"`
}

type skippedFile struct {
	Path    string `json:"path"`
	Reason  string `json:"reason"`
	Added   int    `json:"added"`
	Removed int    `json:"removed"`
}

func skippedFiles(c change.Change) []skippedFile {
	out := []skippedFile{}
	for _, f := range c.SkippedFiles {
		out = append(out, skippedFile(f))
	}
	return out
}

type diffResults struct {
	Files []diffFile `json:"files"`
}

type diffFile struct {
	Path    string       `json:"path"`
	OldPath string       `json:"oldPath,omitempty"`
	Status  patch.Status `json:"status"`
	OldMode string       `json:"oldMode,omitempty"`
	NewMode string       `json:"newMode,omitempty"`
	// Removed is the line count of a deleted file, whose body is not shown.
	Removed int `json:"removed,omitempty"`
	// Parsed is whether Symbols group the changes. Hunks then hold the changed
	// lines outside every symbol.
	Parsed  bool         `json:"parsed"`
	Symbols []diffSymbol `json:"symbols"`
	Hunks   []diffHunk   `json:"hunks"`
}

type lineRange struct {
	Start int `json:"start"`
	End   int `json:"end"`
}

type diffSymbol struct {
	Status    string     `json:"status"`
	Kind      string     `json:"kind"`
	Name      string     `json:"name"`
	Container string     `json:"container"`
	Signature string     `json:"signature"`
	Exported  bool       `json:"exported"`
	Lines     lineRange  `json:"lines"`
	Changes   []diffLine `json:"changes"`
}

type diffHunk struct {
	OldStart int        `json:"oldStart"`
	NewStart int        `json:"newStart"`
	Context  string     `json:"context"`
	Lines    []diffLine `json:"lines"`
}

type diffLine struct {
	Kind      string `json:"kind"`
	Line      int    `json:"line"`
	Text      string `json:"text"`
	NoNewline bool   `json:"noNewline,omitempty"`
	Context   bool   `json:"context,omitempty"`
	// Count, Old and New describe a run of kind formatting, which stands in
	// for its lines. Line is then its first line, in the head when it has one.
	Count int        `json:"count,omitempty"`
	Old   *lineRange `json:"old,omitempty"`
	New   *lineRange `json:"new,omitempty"`
}

type summaryResults struct {
	Files []summaryFile `json:"files"`
	// Symbols and API are absent for a patch, which has no sources.
	Symbols    *symbolSummary  `json:"symbols,omitempty"`
	API        *[]apiChange    `json:"api,omitempty"`
	Complexity *complexityDoc  `json:"complexity,omitempty"`
	Totals     totals          `json:"totals"`
	Tests      change.Tests    `json:"tests"`
	LookAt     []lookAt        `json:"lookAt"`
	Sensitive  []sensitiveFile `json:"sensitive"`
	Secrets    []secretFinding `json:"secrets"`
	// SecretsNotListed counts the credentials past the limit of Secrets.
	SecretsNotListed int      `json:"secretsNotListed,omitempty"`
	Unavailable      []string `json:"unavailable"`
}

type lookAt struct {
	Fact   brief.Kind `json:"fact"`
	Path   string     `json:"path"`
	Line   int        `json:"line,omitempty"`
	Symbol string     `json:"symbol,omitempty"`
	Detail string     `json:"detail"`
}

// secretFinding names a credential by detector, place and the fixed part of
// its format. It has no value.
type secretFinding struct {
	Path     string `json:"path"`
	Line     int    `json:"line"`
	Detector string `json:"detector"`
	Prefix   string `json:"prefix"`
	Length   int    `json:"length,omitempty"`
	Test     bool   `json:"test,omitempty"`
}

type sensitiveFile struct {
	Path    string        `json:"path"`
	OldPath string        `json:"oldPath,omitempty"`
	Status  patch.Status  `json:"status"`
	Kinds   []change.Kind `json:"kinds"`
	// Dependencies is set for a manifest that was parsed, even when it holds
	// no change, and NotParsed for one that was not.
	Dependencies *[]dependency `json:"dependencies,omitempty"`
	NotParsed    bool          `json:"dependenciesNotParsed,omitempty"`
	// NotParsedReason is set for a lockfile that was not parsed. Lockfile is
	// set for a lockfile of any format, and LockfileOnly when no manifest of
	// its ecosystem changed beside it.
	NotParsedReason string `json:"notParsedReason,omitempty"`
	Lockfile        bool   `json:"lockfile,omitempty"`
	LockfileOnly    bool   `json:"lockfileOnly,omitempty"`
	// Workflow is set for a workflow or action file that was parsed, even
	// when it holds no finding, and WorkflowNotParsed for one that was not.
	Workflow          *[]workflowFinding `json:"workflow,omitempty"`
	WorkflowNotParsed bool               `json:"workflowNotParsed,omitempty"`
}

type workflowFinding struct {
	Rule    string `json:"rule"`
	Job     string `json:"job,omitempty"`
	Step    string `json:"step,omitempty"`
	Detail  string `json:"detail"`
	Line    int    `json:"line,omitempty"`
	Notable bool   `json:"notable"`
}

type dependency struct {
	Name   string `json:"name"`
	Change string `json:"change"`
	From   string `json:"from,omitempty"`
	To     string `json:"to,omitempty"`
	Scope  string `json:"scope"`
	Source string `json:"source,omitempty"`
	// Origin is where a source that is not the default registry points, with
	// credentials removed. Integrity is set for a locked package whose
	// checksum changed under one version.
	Origin    string `json:"origin,omitempty"`
	Integrity bool   `json:"integrityChanged,omitempty"`
	// FromScope is where a moved entry was.
	FromScope string `json:"fromScope,omitempty"`
}

type symbolSummary struct {
	Added    int            `json:"added"`
	Removed  int            `json:"removed"`
	Modified int            `json:"modified"`
	Kinds    map[string]int `json:"kinds"`
	Unparsed int            `json:"unparsed"`
	Changed  []symbolEntry  `json:"changed"`
}

type symbolEntry struct {
	Path      string `json:"path"`
	Status    string `json:"status"`
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	Container string `json:"container"`
	Signature string `json:"signature"`
	Exported  bool   `json:"exported"`
	Line      int    `json:"line"`
}

type apiChange struct {
	Path         string `json:"path"`
	Status       string `json:"status"`
	Kind         string `json:"kind"`
	Name         string `json:"name"`
	Container    string `json:"container"`
	Signature    string `json:"signature"`
	OldSignature string `json:"oldSignature,omitempty"`
	Line         int    `json:"line"`
}

type complexityDoc struct {
	Thresholds map[complexity.Mode]complexity.Threshold `json:"thresholds"`
	Functions  []complexityEntry                        `json:"functions"`
}

type complexityEntry struct {
	Path       string `json:"path"`
	Status     string `json:"status"`
	Kind       string `json:"kind"`
	Name       string `json:"name"`
	Container  string `json:"container"`
	Line       int    `json:"line"`
	Unmeasured bool   `json:"unmeasured"`
	// Cyclomatic and Nesting are absent for a function that is unmeasured.
	Cyclomatic *beforeAfter `json:"cyclomatic,omitempty"`
	Nesting    *beforeAfter `json:"nesting,omitempty"`
}

// beforeAfter is a value on each side of the change. A side that does not have
// the function is absent.
type beforeAfter struct {
	Before *int `json:"before,omitempty"`
	After  *int `json:"after,omitempty"`
}

type summaryFile struct {
	Path    string       `json:"path"`
	OldPath string       `json:"oldPath,omitempty"`
	Status  patch.Status `json:"status"`
	OldMode string       `json:"oldMode,omitempty"`
	NewMode string       `json:"newMode,omitempty"`
	Added   int          `json:"added"`
	Removed int          `json:"removed"`
}

type totals struct {
	Files   int `json:"files"`
	Added   int `json:"added"`
	Removed int `json:"removed"`
}

// Facts that a call cannot give are listed in unavailable.
var (
	patchUnavailable = []string{"symbols", "complexity", "api"}
	rangeUnavailable = []string{}
)

// DiffJSON is the document of the diff command.
func DiffJSON(src any, c change.Change) []byte {
	r := diffResults{Files: []diffFile{}}
	for _, f := range c.Files {
		df := diffFile{Path: f.Path, OldPath: f.OldPath, Status: f.Status, OldMode: f.OldMode, NewMode: f.NewMode, Parsed: f.Parsed, Symbols: []diffSymbol{}, Hunks: []diffHunk{}}
		for _, sym := range f.Symbols {
			df.Symbols = append(df.Symbols, diffSymbol{
				Status: sym.Status, Kind: sym.Kind, Name: sym.Name, Container: sym.Container, Signature: sym.Signature,
				Exported: sym.Exported, Lines: lineRange{sym.Start, sym.End}, Changes: jsonLines(sym.Lines),
			})
		}
		if f.Status == patch.Deleted {
			df.Removed = f.Removed
			r.Files = append(r.Files, df)
			continue
		}
		hunks := f.Hunks
		if f.Parsed {
			hunks = f.Outside
		}
		for _, h := range hunks {
			df.Hunks = append(df.Hunks, diffHunk{OldStart: h.OldStart, NewStart: h.NewStart, Context: h.Context, Lines: jsonLines(h.Lines)})
		}
		r.Files = append(r.Files, df)
	}
	return marshal(document{Schema, "diff", src, c.Skipped, skippedFiles(c), r})
}

func jsonLines(lines []patch.Line) []diffLine {
	out := []diffLine{}
	for _, rows := range hunkRows(lines) {
		for _, r := range rows {
			if f := r.formatting; f != nil {
				l := diffLine{Kind: "formatting", Count: f.count, Line: f.old.Start}
				if f.old.Start > 0 {
					l.Old = &f.old
				}
				if f.new.Start > 0 {
					l.New, l.Line = &f.new, f.new.Start
				}
				out = append(out, l)
				continue
			}
			l := diffLine{Kind: "removed", Line: r.old, Text: r.text, NoNewline: r.noNewline}
			switch r.sign {
			case '+':
				l.Kind, l.Line = "added", r.new
			case ' ':
				l.Kind, l.Line, l.Context = "context", r.new, true
			}
			out = append(out, l)
		}
	}
	return out
}

// SummaryJSON is the document of the summary command.
func SummaryJSON(src any, c change.Change) []byte {
	r := summaryResults{Files: []summaryFile{}, Tests: c.Tests(), LookAt: []lookAt{}, Sensitive: []sensitiveFile{}, Secrets: []secretFinding{}, SecretsNotListed: c.SecretsUnlisted, Unavailable: patchUnavailable}
	facts := brief.Patch(c)
	if c.Analyzed {
		r.Unavailable = rangeUnavailable
		r.Symbols, r.API, r.Complexity = symbolsJSON(c), apiJSON(c), complexityJSON(c)
		facts = brief.Range(c)
	}
	for _, f := range facts {
		r.LookAt = append(r.LookAt, lookAt{f.Kind, f.Path, f.Line, f.Symbol, f.Detail})
	}
	for _, s := range c.Sensitive {
		r.Sensitive = append(r.Sensitive, sensitiveJSON(s))
	}
	for _, s := range c.Secrets {
		r.Secrets = append(r.Secrets, secretFinding{s.Path, s.Line, s.Detector, s.Prefix, s.Size, s.Test})
	}
	for _, f := range c.Files {
		r.Files = append(r.Files, summaryFile{f.Path, f.OldPath, f.Status, f.OldMode, f.NewMode, f.Added, f.Removed})
		r.Totals.Added += f.Added
		r.Totals.Removed += f.Removed
	}
	r.Totals.Files = len(c.Files)
	return marshal(document{Schema, "summary", src, c.Skipped, skippedFiles(c), r})
}

func sensitiveJSON(s change.SensitiveFile) sensitiveFile {
	out := sensitiveFile{Path: s.Path, OldPath: s.OldPath, Status: s.Status, Kinds: s.Kinds, NotParsed: s.Manifest == change.ManifestNotParsed,
		NotParsedReason: s.Reason, Lockfile: s.Lockfile, LockfileOnly: s.LockfileOnly}
	if s.Manifest == change.ManifestParsed {
		deps := []dependency{}
		for _, d := range s.Dependencies {
			deps = append(deps, dependency(d))
		}
		out.Dependencies = &deps
	}
	switch s.WorkflowState {
	case change.ManifestParsed:
		findings := []workflowFinding{}
		for _, w := range s.Workflow {
			findings = append(findings, workflowFinding{w.Rule, w.Job, w.Step, w.Detail, w.Line, w.Notable})
		}
		out.Workflow = &findings
	case change.ManifestNotParsed:
		out.WorkflowNotParsed, out.NotParsedReason = true, s.Reason
	}
	return out
}

func symbolsJSON(c change.Change) *symbolSummary {
	n := c.Symbols()
	out := &symbolSummary{Added: n.Added, Removed: n.Removed, Modified: n.Modified, Kinds: n.Kinds, Unparsed: c.Unparsed, Changed: []symbolEntry{}}
	for _, f := range c.Files {
		for _, s := range f.Symbols {
			out.Changed = append(out.Changed, symbolEntry{f.Path, s.Status, s.Kind, s.Name, s.Container, s.Signature, s.Exported, s.Start})
		}
	}
	return out
}

func complexityJSON(c change.Change) *complexityDoc {
	out := &complexityDoc{Thresholds: complexity.Thresholds, Functions: []complexityEntry{}}
	for _, f := range c.Files {
		for _, s := range f.Symbols {
			x := s.Complexity
			if x == nil {
				continue
			}
			e := complexityEntry{Path: f.Path, Status: s.Status, Kind: s.Kind, Name: s.Name, Container: s.Container, Line: s.Start, Unmeasured: x.Unmeasured}
			if !x.Unmeasured {
				e.Cyclomatic, e.Nesting = sides(x, complexity.Cyclomatic), sides(x, complexity.Nesting)
			}
			out.Functions = append(out.Functions, e)
		}
	}
	return out
}

func sides(x *change.Complexity, mode complexity.Mode) *beforeAfter {
	var v beforeAfter
	if x.Before != nil {
		n := x.Before.Value(mode)
		v.Before = &n
	}
	if x.After != nil {
		n := x.After.Value(mode)
		v.After = &n
	}
	return &v
}

func apiJSON(c change.Change) *[]apiChange {
	out := []apiChange{}
	for _, f := range c.Files {
		for _, a := range f.API {
			out = append(out, apiChange{a.Path, a.Status, a.Kind, a.Name, a.Container, a.Signature, a.OldSignature, a.Line})
		}
	}
	return &out
}

// ErrorDocument is what stdout holds on exit 2 with --json.
func ErrorDocument(code, message string) []byte {
	type body struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	return marshal(struct {
		Schema string `json:"schema"`
		Error  body   `json:"error"`
	}{Schema, body{code, message}})
}

func marshal(v any) []byte {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.Encode(v)
	return b.Bytes()
}
