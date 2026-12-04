// Package output renders a change as text and as JSON.
package output

import (
	"bytes"
	"encoding/json"

	"github.com/scoutbin/review/internal/change"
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

// Range is the source of a change read from a repository, as full SHAs.
type Range struct {
	Base        string `json:"base"`
	Head        string `json:"head"`
	WorkingTree bool   `json:"workingTree"`
}

// Header is the first line of the text output.
func (r Range) Header() string {
	base, head := short(r.Base), short(r.Head)
	if r.WorkingTree {
		return "review " + base + "..working tree (base " + base + ", head " + head + " + uncommitted)"
	}
	return "review " + base + ".." + head
}

func short(sha string) string { return sha[:min(len(sha), 7)] }

type document struct {
	Schema  string         `json:"schema"`
	Command string         `json:"command"`
	Range   any            `json:"range"`
	Skipped change.Skipped `json:"skipped"`
	Results any            `json:"results"`
}

type diffResults struct {
	Files []diffFile `json:"files"`
}

type diffFile struct {
	Path    string       `json:"path"`
	OldPath string       `json:"oldPath,omitempty"`
	Status  patch.Status `json:"status"`
	// Removed is the line count of a deleted file, whose body is not shown.
	Removed int        `json:"removed,omitempty"`
	Hunks   []diffHunk `json:"hunks"`
}

type diffHunk struct {
	OldStart int        `json:"oldStart"`
	NewStart int        `json:"newStart"`
	Context  string     `json:"context"`
	Lines    []diffLine `json:"lines"`
}

type diffLine struct {
	Kind string `json:"kind"`
	Line int    `json:"line"`
	Text string `json:"text"`
}

type summaryResults struct {
	Files       []summaryFile `json:"files"`
	Totals      totals        `json:"totals"`
	Tests       change.Tests  `json:"tests"`
	Unavailable []string      `json:"unavailable"`
}

type summaryFile struct {
	Path    string       `json:"path"`
	OldPath string       `json:"oldPath,omitempty"`
	Status  patch.Status `json:"status"`
	Added   int          `json:"added"`
	Removed int          `json:"removed"`
}

type totals struct {
	Files   int `json:"files"`
	Added   int `json:"added"`
	Removed int `json:"removed"`
}

// unavailable are the facts a patch cannot give.
var unavailable = []string{"symbols", "complexity", "api"}

// DiffJSON is the document of the diff command.
func DiffJSON(src any, c change.Change) []byte {
	r := diffResults{Files: []diffFile{}}
	for _, f := range c.Files {
		df := diffFile{Path: f.Path, OldPath: f.OldPath, Status: f.Status, Hunks: []diffHunk{}}
		if f.Status == patch.Deleted {
			df.Removed = f.Removed
			r.Files = append(r.Files, df)
			continue
		}
		for _, h := range f.Hunks {
			dh := diffHunk{OldStart: h.OldStart, NewStart: h.NewStart, Context: h.Context, Lines: []diffLine{}}
			for _, l := range h.Lines {
				kind := "removed"
				if l.Added {
					kind = "added"
				}
				dh.Lines = append(dh.Lines, diffLine{Kind: kind, Line: l.Num, Text: l.Text})
			}
			df.Hunks = append(df.Hunks, dh)
		}
		r.Files = append(r.Files, df)
	}
	return marshal(document{Schema, "diff", src, c.Skipped, r})
}

// SummaryJSON is the document of the summary command.
func SummaryJSON(src any, c change.Change) []byte {
	r := summaryResults{Files: []summaryFile{}, Tests: c.Tests(), Unavailable: unavailable}
	for _, f := range c.Files {
		r.Files = append(r.Files, summaryFile{f.Path, f.OldPath, f.Status, f.Added, f.Removed})
		r.Totals.Added += f.Added
		r.Totals.Removed += f.Removed
	}
	r.Totals.Files = len(c.Files)
	return marshal(document{Schema, "summary", src, c.Skipped, r})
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
