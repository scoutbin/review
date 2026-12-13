package app_test

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/scoutbin/review/internal/app"
)

// repo is a temporary git repository. The test process ignores the user's git
// configuration, so review sees none of it either.
type repo struct {
	t   testing.TB
	dir string
}

func newRepo(t testing.TB, branch string) *repo {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	r := &repo{t: t, dir: t.TempDir()}
	r.git("init", "-q", "-b", branch)
	return r
}

func (r *repo) git(args ...string) string {
	r.t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "commit.gpgsign=false", "-c", "core.autocrlf=false"}, args...)...)
	cmd.Dir = r.dir
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com")
	out, err := cmd.CombinedOutput()
	if err != nil {
		r.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (r *repo) write(path, content string) {
	r.t.Helper()
	full := filepath.Join(r.dir, filepath.FromSlash(path))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		r.t.Fatal(err)
	}
}

func (r *repo) commit(msg string) string {
	r.t.Helper()
	r.git("add", "-A")
	r.git("commit", "-q", "-m", msg)
	return r.git("rev-parse", "HEAD")
}

// sha7 is the short SHA of a ref as review prints it.
func (r *repo) sha7(ref string) string { return r.git("rev-parse", ref)[:7] }

const bigText = 210000 // lines of "line\n", just over change.MaxSize

// fixture builds this history:
//
//	c1 (main) - c3 (main)
//	   \
//	    c2 (feature, checked out) + staged, unstaged and untracked work
func fixture(t testing.TB) *repo {
	r := newRepo(t, "main")
	r.write(".gitignore", "ignored.log\n")
	r.write(".gitattributes", "gen/*.txt linguist-generated\ngen/keep.txt -linguist-generated\nthird/** linguist-vendored\n")
	r.write("a.go", "package a\n\nfunc A() {}\n")
	r.write("go.sum", "example.com/m v1.0.0 h1:a=\n")
	r.write("old/name.txt", "one\ntwo\nthree\nfour\n")
	r.write("gen/out.txt", "1\n")
	r.write("gen/keep.txt", "1\n")
	r.write("third/lib.txt", "1\n")
	r.commit("c1")
	r.git("checkout", "-q", "-b", "feature")
	r.write("feature.go", "package a\n")
	r.write("gen/out.txt", "2\n")
	r.write("gen/keep.txt", "2\n")
	r.write("third/lib.txt", "2\n")
	r.write("big.txt", strings.Repeat("line\n", bigText))
	r.git("mv", "old/name.txt", "old/renamed.txt")
	r.commit("c2")
	r.git("checkout", "-q", "main")
	r.write("main.go", "package main\n")
	r.commit("c3")
	r.git("checkout", "-q", "feature")

	r.write("a.go", "package a\n\nfunc A() {}\n\nfunc B() {}\n")
	r.write("go.sum", "example.com/m v1.1.0 h1:b=\n")
	r.write("staged.go", "package a\n")
	r.git("add", "staged.go")
	r.write("u.txt", "x\r\ny\r\n")
	r.write("empty.txt", "")
	r.write("blob.bin", "a\x00b")
	r.write("ignored.log", "noise\n")
	r.write("big.log", strings.Repeat("line\n", bigText))
	return r
}

func (r *repo) run(t testing.TB, args ...string) result {
	t.Helper()
	return runDeps(t, app.Deps{Stdin: strings.NewReader(""), Dir: r.dir}, args...)
}

// named replaces the short SHAs of refs in out with <ref>.
func (r *repo) named(out string, refs ...string) string {
	for _, ref := range refs {
		out = strings.ReplaceAll(out, r.sha7(ref), "<"+ref+">")
	}
	return out
}

func TestRangeForms(t *testing.T) {
	r := fixture(t)
	testcases := []struct {
		name string
		args []string
		code int
		want string
	}{
		{"two dots compare two commits and ignore the working tree", []string{"summary", "--all", "main..feature"}, 0, `review <main>..<feature>
4 files, 0 symbols changed (0 added, 0 removed, 0 modified), skipped: 1 generated, 1 vendored, 1 large
  big.txt  large, +210000 -0
  gen/out.txt  generated, +1 -1
  third/lib.txt  vendored, +1 -1
deleted: 1 file, 1 line removed
look at:
  ./            code changed, no test changed
  gen/keep.txt  2 lines changed, not parsed
api: no changes
tests: no test file changed (4 other files)
sensitive: none
secrets: none
complexity: no functions changed
unparsed: 1 file, shown as plain hunks in diff
modified:
  gen/keep.txt +1 -1
added:
  feature.go +1 -0
deleted:
  main.go +0 -1
renamed:
  old/name.txt -> old/renamed.txt
symbols: 0 changed
api changes: 0
complexity: 0 functions changed (cyclomatic warn 10, max 20, nesting warn 4, max 6)
next: review diff main..feature for the changed lines
`},
		{"three dots start at the merge base", []string{"summary", "--all", "main...feature"}, 0, `review <base>..<feature>
3 files, 0 symbols changed (0 added, 0 removed, 0 modified), skipped: 1 generated, 1 vendored, 1 large
  big.txt  large, +210000 -0
  gen/out.txt  generated, +1 -1
  third/lib.txt  vendored, +1 -1
look at:
  ./            code changed, no test changed
  gen/keep.txt  2 lines changed, not parsed
api: no changes
tests: no test file changed (3 other files)
sensitive: none
secrets: none
complexity: no functions changed
unparsed: 1 file, shown as plain hunks in diff
modified:
  gen/keep.txt +1 -1
added:
  feature.go +1 -0
renamed:
  old/name.txt -> old/renamed.txt
symbols: 0 changed
api changes: 0
complexity: 0 functions changed (cyclomatic warn 10, max 20, nesting warn 4, max 6)
next: review diff main...feature for the changed lines
`},
		{"no range reads from the merge base to the working tree", []string{"summary"}, 0, `review <base>..working tree (base <base>, head <feature> + uncommitted)
7 files, 1 symbol changed (1 added, 0 removed, 0 modified), skipped: 1 lockfile, 1 generated, 1 vendored, 1 binary, 2 large
look at:
  empty.txt                 untracked, not in git
  u.txt                     untracked, not in git
  go.sum                    dependency file, modified: 1 changed
  go.sum                    lockfile changed without a manifest change
  a.go          function B  exported, added
  ./                        code changed, no test changed
  gen/keep.txt              2 lines changed, not parsed
  u.txt                     2 lines changed, not parsed
api: 1 added, 0 removed, 0 signature changed
tests: no test file changed (7 other files)
sensitive: 1 file (1 dependency)
secrets: none
complexity: 1 function changed, cyclomatic +1 -0, max nesting 0
unparsed: 2 files, shown as plain hunks in diff
next: review diff for the changed lines
`},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			base := r.git("merge-base", "main", "feature")
			first := r.run(t, tc.args...)
			if first.code != tc.code || first.stderr != "" {
				t.Fatalf("code %d, stderr %q\n%s", first.code, first.stderr, first.stdout)
			}
			got := strings.ReplaceAll(r.named(first.stdout, "main", "feature"), base[:7], "<base>")
			if got != tc.want {
				t.Errorf("stdout:\n%s\nwant:\n%s", got, tc.want)
			}
			if again := r.run(t, tc.args...); again != first {
				t.Errorf("a second run differs:\n%s\nvs\n%s", again.stdout, first.stdout)
			}
		})
	}
}

func TestWorkingTreeDiffShowsUntrackedFilesAsAdded(t *testing.T) {
	r := fixture(t)
	if err := os.Symlink("a.go", filepath.Join(r.dir, "link")); err != nil {
		t.Logf("no symlinks: %v", err)
	}
	got := r.run(t, "diff").stdout
	for _, want := range []string{
		"a.go (modified)\n@@ -3 +3,2 @@ package a\n func A() {}\n+\nadded function B()\n@@ +5 @@\n+func B() {}\n",
		"u.txt (added)\n@@ +1,2 @@\n+x\n+y\n",
		"empty.txt (added)\n",
		"staged.go (added)\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("diff lacks %q:\n%s", want, got)
		}
	}
	for _, unwanted := range []string{"ignored.log", "go.sum (", "\r", "blob.bin (", "big.log ("} {
		if strings.Contains(got, unwanted) {
			t.Errorf("diff has %q:\n%s", unwanted, got)
		}
	}
	if _, err := os.Lstat(filepath.Join(r.dir, "link")); err == nil && !strings.Contains(got, "link (added, symlink)\n@@ +1 @@\n+a.go\n\\ No newline at end of file\n") {
		t.Errorf("a symlink is not shown as its target:\n%s", got)
	}
}

func TestRangeJSON(t *testing.T) {
	r := fixture(t)
	testcases := []struct {
		name        string
		args        []string
		base        string
		head        string
		workingTree bool
	}{
		{"commits", []string{"main..feature"}, "main", "feature", false},
		{"merge base", []string{"main...feature"}, r.git("merge-base", "main", "feature"), "feature", false},
		{"working tree", nil, r.git("merge-base", "main", "feature"), "feature", true},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			for _, cmd := range []string{"diff", "summary"} {
				got := r.run(t, append([]string{cmd, "--json"}, tc.args...)...)
				var doc struct {
					Command string
					Range   struct {
						Base, Head  string
						WorkingTree bool
					}
					Skipped map[string]int
				}
				if err := json.Unmarshal([]byte(got.stdout), &doc); err != nil {
					t.Fatalf("%v\n%s", err, got.stdout)
				}
				if doc.Command != cmd || doc.Range.Base != r.git("rev-parse", tc.base) || doc.Range.Head != r.git("rev-parse", tc.head) || doc.Range.WorkingTree != tc.workingTree {
					t.Errorf("%s: command %q range %+v", cmd, doc.Command, doc.Range)
				}
				if doc.Skipped["large"] == 0 {
					t.Errorf("%s: skipped %v lacks the large file", cmd, doc.Skipped)
				}
			}
		})
	}
}

func TestRenameKeepsBothPaths(t *testing.T) {
	r := fixture(t)
	var doc struct {
		Results struct {
			Files []struct{ Path, OldPath, Status string }
		}
	}
	if err := json.Unmarshal([]byte(r.run(t, "diff", "--json", "main...feature").stdout), &doc); err != nil {
		t.Fatal(err)
	}
	for _, f := range doc.Results.Files {
		if f.Path == "old/renamed.txt" && f.OldPath == "old/name.txt" && f.Status == "renamed" {
			return
		}
	}
	t.Errorf("no rename in %+v", doc.Results.Files)
}

func TestRangeErrors(t *testing.T) {
	notRepo := t.TempDir()
	testcases := []struct {
		name string
		args []string
		code string
		msg  string
	}{
		{"unknown ref", []string{"nope..HEAD"}, "range", `"nope" is not a commit: check the name, or fetch it first (git fetch origin <name>)`},
		{"unknown right ref", []string{"HEAD...nope"}, "range", `"nope" is not a commit`},
		{"a tree is not a commit", []string{"HEAD^{tree}..HEAD"}, "range", "is not a commit"},
		{"bare ref", []string{"main"}, "usage", "is not A..B or A...B"},
		{"missing left side", []string{"..HEAD"}, "usage", "needs a ref on both sides"},
		{"missing right side", []string{"HEAD..."}, "usage", "needs a ref on both sides"},
		{"option as the right ref", []string{"HEAD..--output=OUT"}, "range", "is not a commit"},
		{"option as the left ref", []string{"--", "--output=OUT..HEAD"}, "range", "is not a commit"},
		{"help flag as a ref", []string{"--", "-h..HEAD"}, "range", "is not a commit"},
		{"not a repository", []string{"--root", notRepo, "HEAD..HEAD"}, "repo", "not a git repository root"},
	}
	r := fixture(t)
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			out := filepath.Join(r.dir, "OUT")
			args := []string{"summary", "--json"}
			for _, a := range tc.args {
				args = append(args, strings.ReplaceAll(a, "OUT", out))
			}
			got := r.run(t, args...)
			var doc struct {
				Error struct{ Code, Message string }
			}
			if err := json.Unmarshal([]byte(got.stdout), &doc); err != nil {
				t.Fatalf("%v\n%s", err, got.stdout)
			}
			if got.code != 2 || doc.Error.Code != tc.code || !strings.Contains(doc.Error.Message, tc.msg) || !strings.HasPrefix(got.stderr, "error: ") {
				t.Errorf("code %d, error %+v, stderr %q, want code %q containing %q", got.code, doc.Error, got.stderr, tc.code, tc.msg)
			}
			if _, err := os.Lstat(out); err == nil {
				t.Errorf("a ref wrote %s", out)
			}
		})
	}
}

func TestDefaultBranch(t *testing.T) {
	testcases := []struct {
		name    string
		branch  string
		setup   func(r *repo)
		code    int
		errPart string
		// base is the revision the header names as the base.
		base string
	}{
		{"main", "main", func(r *repo) {}, 1, "", "HEAD"},
		{"master without main", "master", func(r *repo) {}, 1, "", "HEAD"},
		{"origin HEAD wins over main", "main", func(r *repo) {
			r.git("update-ref", "refs/remotes/origin/trunk", "HEAD~1")
			r.git("symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/trunk")
		}, 0, "", "HEAD~1"},
		{"origin HEAD that points nowhere falls back to main", "main", func(r *repo) {
			r.git("symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/gone")
		}, 1, "", "HEAD"},
		{"origin main without local main or origin HEAD", "trunk", func(r *repo) {
			r.git("update-ref", "refs/remotes/origin/main", "HEAD~1")
		}, 0, "", "HEAD~1"},
		{"no default branch", "trunk", func(r *repo) {}, 2, "git fetch origin main", ""},
		{"unrelated history", "main", func(r *repo) {
			r.git("checkout", "-q", "--orphan", "other")
			r.write("o.txt", "o\n")
			r.commit("orphan")
		}, 2, "git fetch --unshallow", ""},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			r := newRepo(t, tc.branch)
			r.write("a.txt", "0\n")
			r.commit("c0")
			r.write("a.txt", "1\n")
			r.commit("c1")
			tc.setup(r)
			got := r.run(t, "summary")
			if got.code != tc.code || !strings.Contains(got.stderr, tc.errPart) {
				t.Fatalf("code %d, stderr %q, want code %d containing %q\n%s", got.code, got.stderr, tc.code, tc.errPart, got.stdout)
			}
			if tc.base != "" {
				if want := "review " + r.sha7(tc.base) + "..working tree"; !strings.HasPrefix(got.stdout, want) {
					t.Errorf("header %q, want prefix %q", strings.SplitN(got.stdout, "\n", 2)[0], want)
				}
			}
			if tc.code == 2 && !strings.Contains(got.stderr, "A..B") {
				t.Errorf("stderr %q does not name an explicit range", got.stderr)
			}
		})
	}
}

func TestRootDetection(t *testing.T) {
	r := fixture(t)
	nested := filepath.Join(r.dir, "x", "y")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	gitFile := t.TempDir()
	if err := os.WriteFile(filepath.Join(gitFile, ".git"), []byte("gitdir: "+filepath.Join(r.dir, ".git")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	want := r.run(t, "summary", "main..feature").stdout
	testcases := []struct {
		name string
		deps app.Deps
		args []string
		code int
	}{
		{"walks up from a subdirectory", app.Deps{Stdin: strings.NewReader(""), Dir: nested}, nil, 0},
		{"root flag wins over the current directory", app.Deps{Stdin: strings.NewReader(""), Dir: t.TempDir()}, []string{"--root", r.dir}, 0},
		{"no repository above", app.Deps{Stdin: strings.NewReader(""), Dir: t.TempDir()}, nil, 2},
		{"a .git file marks a root", app.Deps{Stdin: strings.NewReader(""), Dir: filepath.Join(gitFile)}, nil, 0},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			got := runDeps(t, tc.deps, append([]string{"summary", "main..feature"}, tc.args...)...)
			if got.code != tc.code || (tc.code == 0 && got.stdout != want) {
				t.Errorf("code %d, stderr %q\n%s", got.code, got.stderr, got.stdout)
			}
		})
	}
}

func TestGitConfigDoesNotChangeOutput(t *testing.T) {
	r := fixture(t)
	r.write("café.txt", "x\n")
	r.write("notes.txt", "a\nb\nc\nd\ne\nf\ng\nh\n")
	r.commit("more")
	r.write("notes.txt", "a\nb\nc\nd\nE\nf\ng\nh\n")
	r.write("café.txt", "y\n")
	r.write("ignored-by-order.txt", "z\n")
	args := [][]string{{"diff"}, {"summary"}, {"diff", "--json"}, {"diff", "main..feature"}, {"diff", "main...feature"}}
	var before []result
	for _, a := range args {
		before = append(before, r.run(t, a...))
	}
	if !strings.Contains(before[0].stdout, "café.txt") {
		t.Fatalf("the baseline lacks the non-ASCII path:\n%s", before[0].stdout)
	}

	missing := filepath.Join(r.dir, "missing")
	attrs := filepath.Join(t.TempDir(), "attributes")
	if err := os.WriteFile(attrs, []byte("* -diff\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, kv := range [][2]string{
		{"diff.external", missing}, {"diff.noprefix", "true"}, {"diff.mnemonicPrefix", "true"},
		{"diff.srcPrefix", "SRC/"}, {"diff.dstPrefix", "DST/"}, {"diff.algorithm", "patience"},
		{"diff.context", "9"}, {"diff.interHunkContext", "9"}, {"diff.renames", "copies"},
		{"diff.renameLimit", "1"}, {"diff.orderFile", missing}, {"diff.relative", "true"},
		{"diff.indentHeuristic", "false"}, {"diff.suppressBlankEmpty", "true"}, {"diff.submodule", "log"},
		{"diff.ignoreSubmodules", "all"}, {"diff.hostile.textconv", missing}, {"diff.hostile.command", missing},
		{"core.quotePath", "false"}, {"core.attributesFile", attrs}, {"core.fsmonitor", missing},
		{"color.ui", "always"}, {"color.diff", "always"}, {"pager.diff", missing}, {"core.pager", missing},
	} {
		r.git("config", kv[0], kv[1])
	}
	if err := os.WriteFile(filepath.Join(r.dir, ".git", "info", "attributes"), []byte("*.txt diff=hostile\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_EXTERNAL_DIFF", missing)
	t.Setenv("GIT_DIFF_OPTS", "--unified=9")
	t.Setenv("GIT_PAGER", missing)
	t.Setenv("GIT_DIR", missing)
	t.Setenv("GIT_WORK_TREE", missing)
	t.Setenv("GIT_INDEX_FILE", missing)
	for i, a := range args {
		if got := r.run(t, a...); got != before[i] {
			t.Errorf("%v changed with git settings:\n%s\nwas:\n%s", a, got.stdout+got.stderr, before[i].stdout)
		}
	}
}

func TestWorkingTreeLeavesTheRepositoryAlone(t *testing.T) {
	r := fixture(t)
	// A touched file that equals the base makes the index stale, which git would refresh by writing it.
	future := time.Now().Add(time.Hour)
	if err := os.Chtimes(filepath.Join(r.dir, ".gitignore"), future, future); err != nil {
		t.Fatal(err)
	}
	snapshot := func() string {
		var b bytes.Buffer
		for _, p := range []string{"index", "HEAD", "config"} {
			data, err := os.ReadFile(filepath.Join(r.dir, ".git", p))
			if err != nil {
				t.Fatal(err)
			}
			b.Write(data)
		}
		fi, err := os.Stat(filepath.Join(r.dir, ".git", "index"))
		if err != nil {
			t.Fatal(err)
		}
		return b.String() + fi.ModTime().String() + r.git("--no-optional-locks", "status", "--porcelain=v1", "--untracked-files=all")
	}
	before := snapshot()
	for _, cmd := range []string{"diff", "summary"} {
		if got := r.run(t, cmd); got.code != 0 {
			t.Fatalf("code %d: %s", got.code, got.stderr)
		}
	}
	if snapshot() != before {
		t.Error("review changed the index or the repository state")
	}
	if _, err := os.Lstat(filepath.Join(r.dir, ".git", "index.lock")); err == nil {
		t.Error("an index lock was left behind")
	}
}

func TestNoFilesExitsOne(t *testing.T) {
	r := newRepo(t, "main")
	r.write("a.txt", "0\n")
	r.commit("c0")
	r.write("b.txt", "1\n")
	r.commit("c1")
	testcases := []struct {
		name string
		args []string
		code int
	}{
		{"same commit on both sides", []string{"HEAD..HEAD"}, 1},
		{"a commit of changes", []string{"HEAD~1..HEAD"}, 0},
		{"a clean working tree", nil, 1},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			got := r.run(t, append([]string{"summary"}, tc.args...)...)
			if got.code != tc.code {
				t.Errorf("code %d, want %d\n%s", got.code, tc.code, got.stdout)
			}
			if tc.code == 1 && !strings.HasSuffix(got.stdout, "\nno changes\n") {
				t.Errorf("stdout %q", got.stdout)
			}
		})
	}
}

var shortSHA = regexp.MustCompile(`[0-9a-f]{7}`)

func TestHeaderUsesSevenCharacterSHAs(t *testing.T) {
	r := fixture(t)
	header, _, _ := strings.Cut(r.run(t, "summary", "main..feature").stdout, "\n")
	if want := "review " + r.sha7("main") + ".." + r.sha7("feature"); header != want || !shortSHA.MatchString(header) {
		t.Errorf("header %q, want %q", header, want)
	}
}
