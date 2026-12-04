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

// MaxLine is the length in bytes of a changed line above which a file counts
// as minified.
const MaxLine = 4 << 10

// Skipped counts the files left out, by reason.
type Skipped struct {
	Lockfile  int `json:"lockfile"`
	Generated int `json:"generated"`
	Vendored  int `json:"vendored"`
	Binary    int `json:"binary"`
	Minified  int `json:"minified"`
}

// Total is the number of files left out.
func (s Skipped) Total() int {
	return s.Lockfile + s.Generated + s.Vendored + s.Binary + s.Minified
}

// File is a file that is shown, with its changed line counts.
type File struct {
	patch.File
	Added, Removed int
}

// Change is what is left of a patch. Files are in path order.
type Change struct {
	Files   []File
	Skipped Skipped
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

// New drops the skipped files of a patch and counts them.
func New(files []patch.File) Change {
	var c Change
	for _, f := range files {
		switch skip(f) {
		case "lockfile":
			c.Skipped.Lockfile++
		case "vendored":
			c.Skipped.Vendored++
		case "binary":
			c.Skipped.Binary++
		case "generated":
			c.Skipped.Generated++
		case "minified":
			c.Skipped.Minified++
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
	slices.SortStableFunc(c.Files, func(a, b File) int { return cmp.Compare(a.Path, b.Path) })
	return c
}

func skip(f patch.File) string {
	switch {
	case slices.Contains(lockfiles, path.Base(f.Path)):
		return "lockfile"
	case vendored(f.Path):
		return "vendored"
	case f.Status == patch.Binary:
		return "binary"
	}
	reason := ""
	for _, h := range f.Hunks {
		for _, l := range h.Lines {
			if len(l.Text) > MaxLine {
				return "minified"
			}
			if l.Added && generated.MatchString(l.Text) {
				reason = "generated"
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
