package git

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/scoutbin/review/internal/change"
	"github.com/scoutbin/review/internal/patch"
)

// diffArgs fix the format of the diff. A flag stands for each setting that a
// user could change, so the output of a range is the same on every machine.
var diffArgs = []string{
	"diff", "--no-ext-diff", "--no-textconv", "--histogram", "-U1", "--find-renames",
	"--no-color", "--no-relative", "--full-index", "--indent-heuristic", "--inter-hunk-context=0",
	"--src-prefix=a/", "--dst-prefix=b/", "--ignore-submodules=dirty", "--submodule=short",
	"-O" + os.DevNull,
}

// Change is the files of a range, and the skip reason of the paths that the
// diff alone does not tell.
type Change struct {
	Files []patch.File
	Marks map[string]string
}

// Load reads the diff of a range. With the working tree it adds the untracked
// files that are not ignored, as added files. It never writes to the
// repository.
func (r Repo) Load(ctx context.Context, rng Range) (Change, error) {
	attrBase := rng.Base
	if rng.Scope == ScopeUnstaged {
		attrBase = rng.Head
	}
	r.attrSource = attrBase
	if attrBase == "" {
		tree, err := r.emptyTree(ctx)
		if err != nil {
			return Change{}, err
		}
		r.attrSource = tree
	}
	args := slices.Clone(diffArgs)
	if rng.Scope == ScopeStaged {
		args = append(args, "--cached")
	}
	if rng.Scope != ScopeUnstaged {
		base, err := r.diffBase(ctx, rng)
		if err != nil {
			return Change{}, err
		}
		args = append(args, "--end-of-options", base)
	}
	if rng.Scope == ScopeCommits {
		args = append(args, rng.Head)
	}
	out, err := r.git(ctx, "", append(args, "--")...)
	if err != nil {
		return Change{}, err
	}
	files, err := patch.Parse(out)
	if err != nil {
		return Change{}, fail(KindGit, "git diff: %v", err)
	}
	c := Change{Files: files, Marks: map[string]string{}}
	if err := r.markLarge(ctx, c, rng.WorkingTree()); err != nil {
		return Change{}, err
	}
	if rng.WorkingTree() {
		if err := r.addUntracked(ctx, &c); err != nil {
			return Change{}, err
		}
	}
	if attrBase == "" {
		return c, nil
	}
	return c, r.markAttributes(ctx, c)
}

// diffBase is the base of a range as git names it. Without a base commit it
// is the empty tree, which git computes without writing it.
func (r Repo) diffBase(ctx context.Context, rng Range) (string, error) {
	if rng.Base != "" {
		return rng.Base, nil
	}
	return r.emptyTree(ctx)
}

func (r Repo) emptyTree(ctx context.Context) (string, error) {
	out, err := r.git(ctx, "", "hash-object", "-t", "tree", os.DevNull)
	return strings.TrimSpace(out), err
}

// markLarge marks the files over change.MaxSize. A file of the working tree is
// measured on disk, any other by its object.
func (r Repo) markLarge(ctx context.Context, c Change, workingTree bool) error {
	var paths, oids []string
	for _, f := range c.Files {
		deleted := f.Status == patch.Deleted
		if workingTree && !deleted {
			if fi, err := os.Lstat(r.abs(f.Path)); err == nil && fi.Size() > change.MaxSize {
				c.Marks[f.Path] = change.Large
			}
			continue
		}
		oid := f.NewOID
		if deleted {
			oid = f.OldOID
		}
		if oid != "" && strings.Trim(oid, "0") != "" {
			paths, oids = append(paths, f.Path), append(oids, oid)
		}
	}
	if len(oids) == 0 {
		return nil
	}
	out, err := r.git(ctx, strings.Join(oids, "\n")+"\n", "cat-file", "--batch-check")
	if err != nil {
		return err
	}
	for i, line := range strings.Split(strings.TrimSuffix(out, "\n"), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 3 || i >= len(paths) {
			continue
		}
		if size, err := strconv.ParseInt(fields[2], 10, 64); err == nil && size > change.MaxSize {
			c.Marks[paths[i]] = change.Large
		}
	}
	return nil
}

// addUntracked appends the untracked files that are not ignored. Only the
// first change.MaxFiles are read, the rest are marked large unread.
func (r Repo) addUntracked(ctx context.Context, c *Change) error {
	out, err := r.git(ctx, "", "ls-files", "--others", "--exclude-standard", "-z")
	if err != nil {
		return err
	}
	left := budget{bytes: change.MaxTotalSize, lines: change.MaxTotalLines}
	for i, p := range strings.Split(strings.TrimSuffix(out, "\x00"), "\x00") {
		if p == "" {
			continue
		}
		f, large, ok := r.untracked(p, i < change.MaxFiles, &left)
		if !ok {
			continue
		}
		if large {
			c.Marks[p] = change.Large
		}
		c.Files = append(c.Files, f)
	}
	return nil
}

// budget is what the untracked files may still add up to.
type budget struct{ bytes, lines int }

// untracked reads a file as an added file. A symlink is shown as its target
// and is never followed. It reports large for a file that is too large to be
// read, and false for what is not a file or a link, such as a nested
// repository.
func (r Repo) untracked(p string, read bool, left *budget) (f patch.File, large, ok bool) {
	f = patch.File{Path: p, Status: patch.Added, Untracked: true, NewMode: "100644"}
	full := r.abs(p)
	fi, err := os.Lstat(full)
	if err != nil {
		return f, false, false
	}
	var data []byte
	switch {
	case fi.Mode()&os.ModeSymlink != 0:
		target, err := os.Readlink(full)
		if err != nil {
			return f, false, false
		}
		data = []byte(target)
		f.NewMode = patch.LinkMode
	case fi.Mode().IsRegular():
		if fi.Mode()&0o111 != 0 {
			f.NewMode = patch.ExecMode
		}
		if !read || fi.Size() > min(change.MaxSize, int64(left.bytes)) {
			return f, true, true
		}
		file, err := os.Open(full)
		if err != nil {
			return f, false, false
		}
		defer file.Close()
		if data, err = io.ReadAll(io.LimitReader(file, change.MaxSize+1)); err != nil {
			return f, false, false
		}
		if len(data) > change.MaxSize {
			return f, true, true
		}
		left.bytes -= len(data)
	default:
		return f, false, false
	}
	if bytes.IndexByte(data[:min(len(data), 8000)], 0) >= 0 {
		f.Status = patch.Binary
		return f, false, true
	}
	if len(data) > 0 {
		lines := bytes.Count(data, []byte{'\n'}) + 1
		if lines > left.lines {
			return f, true, true
		}
		left.lines -= lines
		h := patch.Hunk{NewStart: 1}
		for i, line := range strings.Split(strings.TrimSuffix(string(data), "\n"), "\n") {
			h.Lines = append(h.Lines, patch.Line{Added: true, Num: i + 1, Text: strings.TrimSuffix(line, "\r")})
		}
		h.Lines[len(h.Lines)-1].NoNewline = data[len(data)-1] != '\n'
		f.Hunks = []patch.Hunk{h}
	}
	return f, false, true
}

// markAttributes marks the files that .gitattributes calls generated or
// vendored, as the base commit has it. The change under review cannot mark
// its own paths.
func (r Repo) markAttributes(ctx context.Context, c Change) error {
	if len(c.Files) == 0 {
		return nil
	}
	var in strings.Builder
	for _, f := range c.Files {
		in.WriteString(f.Path + "\x00")
	}
	out, err := r.git(ctx, in.String(), "check-attr", "-z", "--stdin", "linguist-generated", "linguist-vendored")
	if err != nil {
		return err
	}
	fields := strings.Split(out, "\x00")
	for i := 0; i+2 < len(fields); i += 3 {
		p, attr, value := fields[i], fields[i+1], fields[i+2]
		if value != "set" && value != "true" {
			continue
		}
		switch attr {
		case "linguist-vendored":
			c.Marks[p] = change.Vendored
		case "linguist-generated":
			if c.Marks[p] != change.Vendored {
				c.Marks[p] = change.Generated
			}
		}
	}
	return nil
}

func (r Repo) abs(p string) string { return filepath.Join(r.Dir, filepath.FromSlash(p)) }
