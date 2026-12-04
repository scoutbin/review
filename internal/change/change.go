// Package change reduces a parsed patch to the files a reviewer reads and the
// counts of what was left out.
package change

import (
	"cmp"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/scoutbin/review/internal/patch"
)

// Bounds of what review reads. A file or a line over its bound is skipped, and
// so is every file after the first MaxFiles of a diff.
const (
	MaxLine  = 4 << 10
	MaxSize  = 1 << 20
	MaxFiles = 5000
)

// Reasons a file is skipped.
const (
	Lockfile  = "lockfile"
	Generated = "generated"
	Vendored  = "vendored"
	Binary    = "binary"
	Minified  = "minified"
	Large     = "large"
)

// Skipped counts the files left out, by reason.
type Skipped struct {
	Lockfile  int `json:"lockfile"`
	Generated int `json:"generated"`
	Vendored  int `json:"vendored"`
	Binary    int `json:"binary"`
	Minified  int `json:"minified"`
	Large     int `json:"large"`
}

// Total is the number of files left out.
func (s Skipped) Total() int {
	return s.Lockfile + s.Generated + s.Vendored + s.Binary + s.Minified + s.Large
}

// File is a file that is shown, with its changed line counts. A parsed file
// has its changed lines grouped: Symbols holds the lines inside symbols and
// Outside the rest.
type File struct {
	patch.File
	Added, Removed int
	Parsed         bool
	Symbols        []Symbol
	Outside        []patch.Hunk
	API            []API
}

// Change is what is left of a patch. Files are in path order. Analyzed is set
// when the files were read on both sides, and Unparsed counts the files that
// could not be grouped by symbol.
type Change struct {
	Files    []File
	Skipped  Skipped
	Analyzed bool
	Unparsed int
}

var (
	lockfiles = []string{
		"go.sum", "go.work.sum", "package-lock.json", "npm-shrinkwrap.json", "yarn.lock",
		"pnpm-lock.yaml", "bun.lock", "bun.lockb", "Cargo.lock", "poetry.lock", "uv.lock",
		"Pipfile.lock", "pdm.lock", "composer.lock", "Gemfile.lock", "packages.lock.json",
	}
	vendorDirs = []string{"vendor", "node_modules"}
	generated  = regexp.MustCompile(`^\s*(?://|#|/\*|\*)?\s*Code generated .* DO NOT EDIT\.`)
)

// New drops the skipped files of a patch and counts them. marks names a skip
// reason for a path that the patch alone does not tell, such as an attribute
// or the size of a file. Files after the first MaxFiles, in path order, count
// as large.
func New(files []patch.File, marks map[string]string) Change {
	files = slices.Clone(files)
	slices.SortStableFunc(files, func(a, b patch.File) int { return cmp.Compare(a.Path, b.Path) })
	var c Change
	for i, f := range files {
		reason := Large
		if i < MaxFiles {
			reason = skip(f, marks[f.Path])
		}
		switch reason {
		case Lockfile:
			c.Skipped.Lockfile++
		case Vendored:
			c.Skipped.Vendored++
		case Binary:
			c.Skipped.Binary++
		case Generated:
			c.Skipped.Generated++
		case Minified:
			c.Skipped.Minified++
		case Large:
			c.Skipped.Large++
		default:
			cf := File{File: f}
			for _, h := range f.Hunks {
				for _, l := range h.Lines {
					if l.Added {
						cf.Added++
					} else {
						cf.Removed++
					}
				}
			}
			c.Files = append(c.Files, cf)
		}
	}
	return c
}

func skip(f patch.File, mark string) string {
	switch {
	case slices.Contains(lockfiles, path.Base(f.Path)):
		return Lockfile
	case vendored(f.Path):
		return Vendored
	case f.Status == patch.Binary:
		return Binary
	case mark != "":
		return mark
	}
	reason := ""
	for _, h := range f.Hunks {
		for _, l := range h.Lines {
			if len(l.Text) > MaxLine {
				return Minified
			}
			if l.Added && generated.MatchString(l.Text) {
				reason = Generated
			}
		}
	}
	return reason
}

func vendored(p string) bool {
	dirs := strings.Split(path.Dir(p), "/")
	return slices.ContainsFunc(vendorDirs, func(d string) bool { return slices.Contains(dirs, d) })
}

// Tests says whether test files changed alongside the other files.
type Tests struct {
	TestFiles  int  `json:"testFiles"`
	OtherFiles int  `json:"otherFiles"`
	Alongside  bool `json:"alongside"`
}

// Tests counts the test files and the other files of c.
func (c Change) Tests() Tests {
	var t Tests
	for _, f := range c.Files {
		if IsTest(f.Path) {
			t.TestFiles++
		} else {
			t.OtherFiles++
		}
	}
	t.Alongside = t.TestFiles > 0 && t.OtherFiles > 0
	return t
}
