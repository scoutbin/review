// Package analyze groups the changes of a range by the symbols of both sides
// of each file.
package analyze

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"runtime"
	"slices"
	"sync"

	"github.com/scoutbin/review/internal/change"
	"github.com/scoutbin/review/internal/complexity"
	"github.com/scoutbin/review/internal/git"
	"github.com/scoutbin/review/internal/patch"
	"github.com/scoutbin/review/internal/secret"
	"github.com/scoutbin/syntax/engine"
	"github.com/scoutbin/syntax/lang"
	"github.com/scoutbin/syntax/symbols"
)

// errUnparsed is a file that is shown as plain hunks: a side has no grammar,
// is too large or does not parse.
var errUnparsed = errors.New("file is not parsed")

var bom = []byte("\xef\xbb\xbf")

// side is one parsed side of a file. A side that does not exist is the zero
// value. Src and Lang stay with the symbols so that a measure over the syntax
// tree can read the same bytes.
type side struct {
	Src  []byte
	Lang lang.Language
	File symbols.File
}

// Run reads both sides of the files of c, parses them and groups the changed
// lines by symbol. A file that cannot be parsed keeps its plain hunks and is
// counted in Unparsed. Files are parsed concurrently and keep their order. An
// error is a failure of git, never of a file.
func Run(ctx context.Context, eng *engine.Engine, src *git.Sources, c change.Change) (change.Change, error) {
	files := make([]change.File, len(c.Files))
	errs := make([]error, len(c.Files))
	sem := make(chan struct{}, runtime.GOMAXPROCS(0))
	var wg sync.WaitGroup
	for i, f := range c.Files {
		sem <- struct{}{}
		wg.Add(1)
		go func() {
			defer func() { <-sem; wg.Done() }()
			files[i], errs[i] = inspect(ctx, eng, src, f)
		}()
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		return change.Change{}, err
	}
	sensitive, err := readManifests(src, c)
	if err != nil {
		return change.Change{}, err
	}
	if err := readWorkflows(src, sensitive, vendoredPaths(c)); err != nil {
		return change.Change{}, err
	}
	redactSensitive(sensitive)
	c.Files, c.Sensitive, c.Analyzed = files, sensitive, true
	for _, f := range files {
		if len(f.Hunks) > 0 && !f.Parsed {
			c.Unparsed++
		}
	}
	return c, nil
}

// inspect groups the changes of one file. A file without changed lines, such
// as a pure rename, is left as it is.
func inspect(ctx context.Context, eng *engine.Engine, src *git.Sources, f change.File) (change.File, error) {
	if len(f.Hunks) == 0 {
		return f, nil
	}
	oldPath := f.OldPath
	if oldPath == "" {
		oldPath = f.Path
	}
	base, err := parse(ctx, eng, oldPath, src.Base, f.File)
	if err == nil {
		var head side
		if head, err = parse(ctx, eng, f.Path, src.Head, f.File); err == nil {
			res := Compare(f.Path, cmp.Or(head.Lang.ID, base.Lang.ID), base, head, f.Hunks)
			measure(ctx, eng, [2]side{base, head}, &res)
			f.Parsed, f.Symbols, f.Outside, f.API = true, res.Symbols, res.Outside, res.API
			for _, imp := range head.File.Imports {
				f.Imports = append(f.Imports, redact(imp.Path))
			}
			redactSymbols(f.Symbols, f.API)
		}
	}
	if errors.Is(err, errUnparsed) {
		return f, nil
	}
	return f, err
}

// measure sets the complexity of the callable symbols of res. A side is parsed
// again for its syntax tree, only when a changed callable symbol stands in it
// and its language has a table.
func measure(ctx context.Context, eng *engine.Engine, sides [2]side, res *Result) {
	var of [2][]complexity.Result
	for s, sd := range sides {
		need := slices.ContainsFunc(res.Refs, func(r [2]int) bool {
			return r[s] >= 0 && sd.File.Symbols[r[s]].Kind.Callable()
		})
		if !need || !complexity.Supported(sd.Lang.ID) {
			continue
		}
		if nodes, err := eng.Nodes(ctx, sd.Lang, sd.Src); err == nil {
			of[s] = complexity.Of(sd.Lang.ID, sd.Src, nodes, sd.File.Symbols)
		}
	}
	for i, r := range res.Refs {
		ref := r[0]
		if ref < 0 {
			ref = r[1]
		}
		side := sides[0]
		if r[0] < 0 {
			side = sides[1]
		}
		if !side.File.Symbols[ref].Kind.Callable() {
			continue
		}
		var m [2]*complexity.Measure
		c := &change.Complexity{}
		for s := range m {
			switch {
			case r[s] < 0:
			case of[s] == nil || !of[s][r[s]].OK:
				c.Unmeasured = true
			default:
				v := of[s][r[s]].Measure
				m[s] = &v
			}
		}
		if !c.Unmeasured {
			c.Before, c.After = m[0], m[1]
		}
		res.Symbols[i].Complexity = c
	}
}

// parse reads one side of a file with read and extracts its symbols. A side
// that is absent has none.
func parse(ctx context.Context, eng *engine.Engine, name string, read func(patch.File) ([]byte, error), f patch.File) (side, error) {
	data, err := read(f)
	switch {
	case errors.Is(err, git.ErrAbsent):
		return side{}, nil
	case errors.Is(err, git.ErrUnusable):
		return side{}, errUnparsed
	case err != nil:
		return side{}, err
	}
	data = bytes.TrimPrefix(data, bom)
	l, ok := lang.Detect(name, data[:min(len(data), 256)])
	if !ok || longLine(data) {
		return side{}, errUnparsed
	}
	file, err := eng.Extract(ctx, l, data)
	if err != nil {
		return side{}, errUnparsed
	}
	return side{Src: data, Lang: l, File: file}, nil
}

// longLine reports whether a line of data is over change.MaxLine.
func longLine(data []byte) bool {
	for len(data) > 0 {
		line, rest, _ := bytes.Cut(data, []byte("\n"))
		if len(line) > change.MaxLine {
			return true
		}
		data = rest
	}
	return false
}

// redact masks the credentials in text that is cut from the source of a file,
// as the hunks of a change are masked already.
func redact(s string) string {
	if ms := secret.Find(s); len(ms) > 0 {
		return secret.Redact(s, ms)
	}
	return s
}

func redactSymbols(symbols []change.Symbol, api []change.API) {
	for i := range symbols {
		s := &symbols[i]
		s.Container, s.Name, s.Signature = redact(s.Container), redact(s.Name), redact(s.Signature)
	}
	for i := range api {
		a := &api[i]
		a.Container, a.Name, a.Signature, a.OldSignature = redact(a.Container), redact(a.Name), redact(a.Signature), redact(a.OldSignature)
	}
}

// redactSensitive masks the credentials in the text that dependency and
// workflow findings copy from manifests and workflows. Both slices were built
// by this run, so they are changed in place.
func redactSensitive(files []change.SensitiveFile) {
	for _, f := range files {
		for i := range f.Dependencies {
			d := &f.Dependencies[i]
			d.Name, d.From, d.To, d.Source, d.Origin = redact(d.Name), redact(d.From), redact(d.To), redact(d.Source), redact(d.Origin)
		}
		for i := range f.Workflow {
			w := &f.Workflow[i]
			w.Job, w.Step = redact(w.Job), redact(w.Step)
			for k := range w.Parts {
				w.Parts[k].Text = redact(w.Parts[k].Text)
			}
			w.Detail = w.Parts.String()
		}
	}
}
