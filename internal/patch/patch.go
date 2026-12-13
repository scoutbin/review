// Package patch parses unified diffs, as git diff and diff -u write them.
package patch

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Status is what happened to a file.
type Status string

const (
	Added    Status = "added"
	Deleted  Status = "deleted"
	Modified Status = "modified"
	Renamed  Status = "renamed"
	ModeOnly Status = "mode"
	Binary   Status = "binary"
)

// Modes of a file that are not a regular file: a script that runs, a link that
// points elsewhere and a submodule.
const (
	ExecMode    = "100755"
	LinkMode    = "120000"
	GitlinkMode = "160000"
)

// File is the change of one file. Path is the new path, or the old path of a
// deleted file. OldPath is set for a rename. OldOID and NewOID are the object
// names of the index line, abbreviated unless the patch has full ones.
type File struct {
	Path    string
	OldPath string
	Status  Status
	Hunks   []Hunk
	OldOID  string
	NewOID  string
	// OldMode and NewMode are the file modes such as "100644", empty where the
	// patch does not tell one.
	OldMode string
	NewMode string
	// Untracked is set on a file git does not track, which is read from disk.
	Untracked bool
}

// Hunk is one changed region. Context is the text git puts after the second
// @@, usually the enclosing function. Lines holds the changed lines only.
// OldStart and NewStart name the first line shown, which is the context line
// before the first run when it has one.
type Hunk struct {
	OldStart int
	NewStart int
	Context  string
	Lines    []Line
}

// Line is an added or removed line. Num is its line number in the new file for
// an added line and in the old file for a removed one. Start marks the first
// line of a run: the changed lines of a hunk with no unchanged line between
// them. A removed line after an added one starts a run too. NoNewline is set
// where the patch marks the line as the end of its file without a newline.
//
// Before is the unchanged line just above a run, set on its first line, and
// After the one just below it, set on its last line. Of the context a patch
// holds only these two are kept. A context line is never a changed line: it is
// not in Hunk.Lines.
//
// Formatting and FormattingRun are set by the change package: Formatting on a
// line that only changes formatting, FormattingRun on every line of a run that
// does so as a whole.
type Line struct {
	Added         bool
	Start         bool
	NoNewline     bool
	Formatting    bool
	FormattingRun bool
	Num           int
	Text          string
	Before        *Context
	After         *Context
}

// Context is an unchanged line, with its number in the old and the new file.
type Context struct {
	Old, New  int
	Text      string
	NoNewline bool
}

var hunkHeader = regexp.MustCompile(`^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@ ?(.*)$`)

const devNull = "/dev/null"

// MaxLines is the most hunk lines a patch may have. Memory grows with the
// lines, not the bytes: a 64 MiB patch of two-byte lines would take gigabytes.
// A patch of ordinary lines of that size has about two million.
const MaxLines = 1 << 22

type parser struct {
	rest string
	line int
	// hunkLines counts the lines read inside hunks.
	hunkLines int

	files []File
	cur   *File
	// git is set for a file that began with a diff --git line.
	git bool
	// inHeader is true from a file's first line until its --- line or first hunk.
	inHeader bool
}

// Parse reads a unified diff. Text outside the files, such as a commit message,
// is ignored. A hunk that ends early or has a line of no known kind is an
// error.
func Parse(patch string) ([]File, error) {
	p := &parser{rest: patch}
	for {
		line, ok := p.next()
		if !ok {
			break
		}
		if err := p.top(line); err != nil {
			return nil, err
		}
	}
	p.flush()
	return p.files, nil
}

func (p *parser) next() (string, bool) {
	if p.rest == "" {
		return "", false
	}
	line, rest, _ := strings.Cut(p.rest, "\n")
	p.rest = rest
	p.line++
	return strings.TrimSuffix(line, "\r"), true
}

func (p *parser) peek() string {
	line, _, _ := strings.Cut(p.rest, "\n")
	return strings.TrimSuffix(line, "\r")
}

func (p *parser) flush() {
	if p.cur == nil {
		return
	}
	if p.git && p.cur.Status == Modified && len(p.cur.Hunks) == 0 {
		p.cur.Status = ModeOnly
	}
	if p.cur.OldPath == p.cur.Path {
		p.cur.OldPath = ""
	}
	p.files = append(p.files, *p.cur)
	p.cur = nil
}

func (p *parser) begin(git bool) {
	p.flush()
	p.cur = &File{Status: Modified}
	p.git = git
	p.inHeader = true
}

func (p *parser) top(line string) error {
	switch {
	case strings.HasPrefix(line, "diff --git "):
		p.begin(true)
		p.cur.OldPath, p.cur.Path = splitGitHeader(line[len("diff --git "):])
	case strings.HasPrefix(line, "--- ") && strings.HasPrefix(p.peek(), "+++ "):
		if p.cur == nil || !p.git || !p.inHeader {
			p.begin(false)
		}
		next, _ := p.next()
		p.setPaths(markerPath(line[4:], "a/", p.git), markerPath(next[4:], "b/", p.git))
		p.inHeader = false
	case strings.HasPrefix(line, "@@"):
		return p.hunk(line)
	case p.git && p.inHeader:
		p.extended(line)
	case p.cur == nil || !p.git:
		if oldPath, newPath, ok := plainBinary(line); ok {
			p.begin(false)
			p.cur.Status = Binary
			p.cur.OldPath, p.cur.Path = oldPath, newPath
		}
	}
	return nil
}

func (p *parser) setPaths(oldPath, newPath string) {
	f := p.cur
	switch {
	case oldPath == devNull:
		f.Path, f.OldPath = newPath, ""
		f.Status = Added
	case newPath == devNull:
		f.Path, f.OldPath = oldPath, ""
		f.Status = Deleted
	case p.git:
		f.Path, f.OldPath = newPath, oldPath
	default:
		f.Path, f.OldPath = newPath, ""
	}
	if f.OldPath == f.Path {
		f.OldPath = ""
	}
}

func (p *parser) extended(line string) {
	f := p.cur
	switch {
	case strings.HasPrefix(line, "old mode "):
		f.OldMode = line[len("old mode "):]
	case strings.HasPrefix(line, "new mode "):
		f.NewMode = line[len("new mode "):]
	case strings.HasPrefix(line, "new file mode "):
		f.Status, f.OldPath, f.NewMode = Added, "", line[len("new file mode "):]
	case strings.HasPrefix(line, "deleted file mode "):
		f.Status, f.OldPath, f.OldMode = Deleted, "", line[len("deleted file mode "):]
	case strings.HasPrefix(line, "rename from "):
		f.Status = Renamed
		f.OldPath, _ = unquote(line[len("rename from "):])
	case strings.HasPrefix(line, "rename to "):
		f.Status = Renamed
		f.Path, _ = unquote(line[len("rename to "):])
	case strings.HasPrefix(line, "index "):
		names, mode, _ := strings.Cut(line[len("index "):], " ")
		f.OldOID, f.NewOID, _ = strings.Cut(names, "..")
		if mode != "" {
			f.OldMode, f.NewMode = mode, mode
		}
	case strings.HasPrefix(line, "Binary files "), line == "GIT binary patch":
		f.Status = Binary
	}
}

func (p *parser) hunk(line string) error {
	if p.cur == nil {
		return fmt.Errorf("line %d: hunk outside a file", p.line)
	}
	m := hunkHeader.FindStringSubmatch(line)
	if m == nil {
		return fmt.Errorf("line %d: bad hunk header", p.line)
	}
	p.inHeader = false
	h := Hunk{OldStart: atoi(m[1]), NewStart: atoi(m[3]), Context: m[5]}
	oldLeft, newLeft := count(m[2]), count(m[4])
	oldNum, newNum := h.OldStart, h.NewStart
	start, last := true, byte(' ')
	changed := false
	var ctx, before *Context
	for oldLeft > 0 || newLeft > 0 {
		l, ok := p.next()
		if !ok {
			return fmt.Errorf("line %d: hunk ends early", p.line)
		}
		if p.hunkLines++; p.hunkLines > MaxLines {
			return fmt.Errorf("patch is over %d lines, use a narrower range", MaxLines)
		}
		kind := byte(' ')
		if l != "" {
			kind = l[0]
		}
		switch {
		case kind == ' ' && oldLeft > 0 && newLeft > 0:
			ctx = &Context{Old: oldNum, New: newNum}
			if l != "" {
				ctx.Text = l[1:]
			}
			if changed {
				h.Lines[len(h.Lines)-1].After = ctx
			}
			oldLeft--
			newLeft--
			oldNum++
			newNum++
			start, changed, before = true, false, ctx
		case kind == '-' && oldLeft > 0:
			h.Lines = append(h.Lines, Line{Start: start || last == '+', Num: oldNum, Text: l[1:], Before: before})
			oldLeft--
			oldNum++
			start, last, changed, before = false, kind, true, nil
		case kind == '+' && newLeft > 0:
			h.Lines = append(h.Lines, Line{Added: true, Start: start, Num: newNum, Text: l[1:], Before: before})
			newLeft--
			newNum++
			start, last, changed, before = false, kind, true, nil
		case kind == '\\':
			h.markNoNewline(changed, ctx)
		default:
			return fmt.Errorf("line %d: unexpected line in hunk", p.line)
		}
	}
	if strings.HasPrefix(p.peek(), `\`) {
		p.next()
		h.markNoNewline(changed, ctx)
	}
	if len(h.Lines) > 0 && h.Lines[0].Before != nil {
		h.OldStart, h.NewStart = h.Lines[0].Before.Old, h.Lines[0].Before.New
	}
	p.cur.Hunks = append(p.cur.Hunks, h)
	return nil
}

// markNoNewline flags the line the marker follows: the last changed line, or
// ctx when a context line came after it.
func (h *Hunk) markNoNewline(changed bool, ctx *Context) {
	switch {
	case changed:
		h.Lines[len(h.Lines)-1].NoNewline = true
	case ctx != nil:
		ctx.NoNewline = true
	}
}

func atoi(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

// count is the line count of a hunk header, which is 1 when omitted.
func count(s string) int {
	if s == "" {
		return 1
	}
	return atoi(s)
}
