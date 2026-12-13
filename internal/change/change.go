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
	"github.com/scoutbin/syntax/lang"
)

// Bounds of what review reads. A file or a line over its bound is skipped, and
// so is every file after the first MaxFiles of a diff.
const (
	MaxLine  = 4 << 10
	MaxSize  = 1 << 20
	MaxFiles = 5000
	// MaxTotalSize and MaxTotalLines bound what the untracked files of a
	// working tree add together. A file past them is skipped unread, as large.
	MaxTotalSize  = 32 << 20
	MaxTotalLines = 1 << 20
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
	// Imports are the import paths of the head side of a parsed file.
	Imports []string
}

// SkippedFile is a file left out, with the reason and its changed line counts.
type SkippedFile struct {
	Path    string
	Reason  string
	Added   int
	Removed int
}

// Change is what is left of a patch. Files are in path order. SkippedFiles
// lists each file counted in Skipped, in path order. Sensitive lists the files
// of every kind of sensitive file, shown or not, in path order. Analyzed is
// set when the files were read on both sides, and Unparsed counts the files
// that could not be grouped by symbol. Secrets lists the credentials on added
// lines of every file, shown or skipped, in path and line order, up to
// MaxSecrets, and SecretsUnlisted counts those past the limit.
type Change struct {
	Files           []File
	Skipped         Skipped
	SkippedFiles    []SkippedFile
	Sensitive       []SensitiveFile
	Secrets         []Secret
	SecretsUnlisted int
	Analyzed        bool
	Unparsed        int
}

// headLines is how many lines from the top of a file may carry the generated
// marker.
const headLines = 5

var (
	lockfiles = []string{
		"go.sum", "go.work.sum", "package-lock.json", "npm-shrinkwrap.json", "yarn.lock",
		"pnpm-lock.yaml", "bun.lock", "bun.lockb", "Cargo.lock", "poetry.lock", "uv.lock",
		"Pipfile.lock", "pdm.lock", "composer.lock", "Gemfile.lock", "packages.lock.json",
	}
	// minNames end the names of minified scripts and styles and of source
	// maps. Other languages run a .min. file like any other source.
	minNames   = []string{".min.js", ".min.mjs", ".min.cjs", ".min.css", ".map"}
	vendorDirs = []string{"vendor", "node_modules"}
	generated  = regexp.MustCompile(`^\s*(?://|#|/\*|\*)?\s*Code generated .* DO NOT EDIT\.`)
)

// New drops the skipped files of a patch and counts them. marks names a skip
// reason for a path that the patch alone does not tell, such as an attribute
// or the size of a file. Files after the first MaxFiles, in path order, count
// as large. Every file is checked for sensitive kinds and credentials,
// whatever its skip reason or place, and the lines of the files kept are
// masked.
func New(files []patch.File, marks map[string]string) Change {
	files = slices.Clone(files)
	slices.SortStableFunc(files, func(a, b patch.File) int { return cmp.Compare(a.Path, b.Path) })
	var c Change
	for i, f := range files {
		if s, ok := sensitive(f); ok {
			c.Sensitive = append(c.Sensitive, s)
		}
		reason := Large
		if i < MaxFiles {
			reason = skip(f, marks[f.Path])
		}
		added, removed := counts(f)
		marked := f
		if reason == "" {
			marked = markFormatting(f)
		}
		masked, found, over := maskSecrets(marked, MaxSecrets-len(c.Secrets))
		c.Secrets, c.SecretsUnlisted = append(c.Secrets, found...), c.SecretsUnlisted+over
		switch reason {
		case "":
			c.Files = append(c.Files, File{File: masked, Added: added, Removed: removed})
			continue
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
		}
		c.SkippedFiles = append(c.SkippedFiles, SkippedFile{Path: f.Path, Reason: reason, Added: added, Removed: removed})
	}
	return c
}

func counts(f patch.File) (added, removed int) {
	for _, h := range f.Hunks {
		for _, l := range h.Lines {
			if l.Added {
				added++
			} else {
				removed++
			}
		}
	}
	return added, removed
}

func skip(f patch.File, mark string) string {
	special := f.NewMode == patch.ExecMode || f.NewMode == patch.LinkMode
	switch {
	case !special && slices.Contains(lockfiles, path.Base(f.Path)):
		return Lockfile
	case !special && vendored(f.Path):
		return Vendored
	case f.Status == patch.Binary:
		return Binary
	case mark == Large || (mark != "" && !special):
		return mark
	case special:
		return ""
	}
	return fromContent(f)
}

// fromContent reads the name and the changed lines of a file. A file is
// minified when its name says so or when every non-blank changed line is over
// MaxLine, so one long line never hides the rest. A marker added in the first
// lines makes a file generated only when the file is new or replaces a marker,
// so adding one to existing code never hides it.
func fromContent(f patch.File) string {
	name := path.Base(f.Path)
	if slices.ContainsFunc(minNames, func(suffix string) bool { return strings.HasSuffix(name, suffix) }) {
		return Minified
	}
	var lines, long int
	var addedMarker, removedMarker bool
	for _, h := range f.Hunks {
		for _, l := range h.Lines {
			if strings.TrimSpace(l.Text) == "" {
				continue
			}
			lines++
			if len(l.Text) > MaxLine {
				long++
			}
			if l.Num <= headLines && generated.MatchString(l.Text) {
				if l.Added {
					addedMarker = true
				} else {
					removedMarker = true
				}
			}
		}
	}
	switch {
	case lines > 0 && long == lines:
		return Minified
	case addedMarker && (f.Status == patch.Added || removedMarker):
		return Generated
	}
	return ""
}

func vendored(p string) bool {
	first, _, nested := strings.Cut(p, "/")
	return nested && slices.Contains(vendorDirs, first)
}

// Tests says whether test files changed alongside the other files. TestFiles
// counts the test files with a language, deleted ones included, and Deleted
// how many of them are gone. A file in a test directory without a language,
// such as a fixture, is in neither count.
type Tests struct {
	TestFiles  int  `json:"testFiles"`
	OtherFiles int  `json:"otherFiles"`
	Alongside  bool `json:"alongside"`
	Deleted    int  `json:"deleted"`
}

// Tests counts the test files and the other files of c.
func (c Change) Tests() Tests {
	var t Tests
	for _, f := range c.Files {
		_, code := lang.Detect(f.Path, nil)
		switch {
		case !IsTest(f.Path):
			t.OtherFiles++
		case !code:
		case f.Status == patch.Deleted:
			t.TestFiles++
			t.Deleted++
		default:
			t.TestFiles++
		}
	}
	t.Alongside = t.TestFiles > 0 && t.OtherFiles > 0
	return t
}
