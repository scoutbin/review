package app_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/scoutbin/review/internal/app"
	"github.com/scoutbin/spine"
	"github.com/scoutbin/spine/term"
)

const manifest = `{"name":"review","repo":"scoutbin/review","summary":"Deterministic facts about a change for reviewers","license":"Apache-2.0"}`

// columns collapses the padding between the columns of the look at list, which
// depends on the other rows.
func columns(s string) string {
	return paddedColumns.ReplaceAllString(s, "$1  ")
}

var paddedColumns = regexp.MustCompile(`(\S) {2,}`)

type result struct {
	code   int
	stdout string
	stderr string
}

func runWith(t testing.TB, stdin io.Reader, piped bool, args ...string) result {
	t.Helper()
	return runDeps(t, app.Deps{Stdin: stdin, StdinPatch: piped}, args...)
}

// compiledDir is the compiled grammar cache that every test shares, so the
// grammars are compiled once per run of the tests.
var compiledDir string

func TestMain(m *testing.M) {
	tmp, err := os.MkdirTemp("", "review-test")
	if err != nil {
		panic(err)
	}
	compiledDir = filepath.Join(tmp, "code")
	code := m.Run()
	os.RemoveAll(tmp)
	os.Exit(code)
}

func runDeps(t testing.TB, deps app.Deps, args ...string) result {
	t.Helper()
	if deps.CompiledDir == "" {
		deps.CompiledDir = compiledDir
	}
	var stdout, stderr bytes.Buffer
	env := spine.Env{
		Stdout: &stdout,
		Stderr: &stderr,
		Detect: func(bool, bool) term.Mode { return term.Mode{} },
	}
	env.OnUsageError = app.OnUsageError(env)
	code := app.Run(spine.MustLoad([]byte(manifest)), env, deps, args)
	return result{code, stdout.String(), stderr.String()}
}

func run(t testing.TB, stdin string, args ...string) result {
	t.Helper()
	return runWith(t, strings.NewReader(stdin), true, args...)
}

func testdata(t testing.TB, name string) string {
	t.Helper()
	b, err := os.ReadFile("../testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestCommandsOutput(t *testing.T) {
	patch := testdata(t, "change.patch")
	testcases := []struct {
		name   string
		args   []string
		golden string
	}{
		{"diff", []string{"diff"}, "diff.txt"},
		{"summary by default", nil, "summary.txt"},
		{"diff with - as the range", []string{"diff", "-"}, "diff.txt"},
		{"summary", []string{"summary"}, "summary.txt"},
		{"summary with all", []string{"summary", "--all"}, "summary.all.txt"},
		{"diff json", []string{"diff", "--json"}, "diff.json"},
		{"summary json", []string{"summary", "--json"}, "summary.json"},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			first := run(t, patch, tc.args...)
			if first.code != 0 || first.stderr != "" {
				t.Fatalf("code %d, stderr %q", first.code, first.stderr)
			}
			if want := testdata(t, tc.golden); first.stdout != want {
				t.Errorf("stdout:\n%s\nwant:\n%s", first.stdout, want)
			}
			if again := run(t, patch, tc.args...); again != first {
				t.Errorf("a second run differs:\n%s\nvs\n%s", again.stdout, first.stdout)
			}
		})
	}
}

func TestExitCodes(t *testing.T) {
	lockfileOnly := "diff --git a/go.sum b/go.sum\n--- a/go.sum\n+++ b/go.sum\n@@ -1 +1 @@\n-a\n+b\n"
	testcases := []struct {
		name       string
		stdin      string
		args       []string
		code       int
		stdout     string
		stderrPart string
	}{
		{"empty input", "", []string{"summary"}, 1, "review patch from stdin\nno changes\n", ""},
		{"text without a diff", "just a message\n", []string{"diff"}, 1, "review patch from stdin\nno changes\n", ""},
		{"only skipped files", lockfileOnly, []string{"diff"}, 0, "review patch from stdin\nskipped: 1 lockfile\n  go.sum  lockfile, +1 -1\nno reviewable files\n", ""},
		{"truncated hunk", "--- a/f\n+++ b/f\n@@ -1,3 +1,3 @@\n a\n", []string{"diff"}, 2, "", "hunk ends early"},
		{"root with a patch", "", []string{"diff", "-", "--root", "."}, 2, "", "--root does not apply"},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			got := run(t, tc.stdin, tc.args...)
			if got.code != tc.code || got.stdout != tc.stdout || !strings.Contains(got.stderr, tc.stderrPart) {
				t.Errorf("code %d stdout %q stderr %q, want code %d stdout %q stderr containing %q",
					got.code, got.stdout, got.stderr, tc.code, tc.stdout, tc.stderrPart)
			}
		})
	}
}

func TestStdinSelection(t *testing.T) {
	patch := "diff --git a/a b/a\nold mode 100644\nnew mode 100755\n"
	testcases := []struct {
		name  string
		piped bool
		args  []string
		code  int
	}{
		{"piped without a range", true, nil, 0},
		{"terminal with - as the range", false, []string{"-"}, 0},
		{"piped with a range", true, []string{"HEAD~1"}, 2},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			got := runWith(t, strings.NewReader(patch), tc.piped, tc.args...)
			if got.code != tc.code {
				t.Errorf("code %d, want %d (stderr %q)", got.code, tc.code, got.stderr)
			}
		})
	}
}

func TestInputOverLimitIsAnError(t *testing.T) {
	got := run(t, strings.Repeat("a", 64<<20+1), "diff", "--json")
	if got.code != 2 || !strings.Contains(got.stderr, "over 64 MiB") {
		t.Fatalf("code %d, stderr %q", got.code, got.stderr)
	}
	var doc struct {
		Schema string `json:"schema"`
		Error  struct{ Code, Message string }
	}
	if err := json.Unmarshal([]byte(got.stdout), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Schema != "review/1" || doc.Error.Code != "input" {
		t.Errorf("error document = %+v", doc)
	}
}

func TestTextEscapesControlCharactersJSONKeepsThem(t *testing.T) {
	patch := "diff --git a/x\x1b[2Jy b/x\x1b[2Jy\n--- a/x\x1b[2Jy\n+++ b/x\x1b[2Jy\n@@ -1 +1 @@ f\x1b]0;t\a\n-a\n+b\x1b[31m\n"
	text := run(t, patch, "diff")
	if strings.ContainsAny(text.stdout, "\x1b\a") {
		t.Errorf("text output has a control character: %q", text.stdout)
	}
	for _, want := range []string{`x\x1b[2Jy`, `f\x1b]0;t\x07`, `b\x1b[31m`} {
		if !strings.Contains(text.stdout, want) {
			t.Errorf("text output lacks %q: %q", want, text.stdout)
		}
	}
	var doc struct {
		Results struct{ Files []struct{ Path string } }
	}
	if err := json.Unmarshal([]byte(run(t, patch, "diff", "--json").stdout), &doc); err != nil {
		t.Fatal(err)
	}
	if got := doc.Results.Files[0].Path; got != "x\x1b[2Jy" {
		t.Errorf("json path = %q", got)
	}
}

func manyPackages(n int) string {
	var b strings.Builder
	for i := range n {
		name := fmt.Sprintf("pkg%02d/a.go", i)
		fmt.Fprintf(&b, "diff --git a/%[1]s b/%[1]s\n--- a/%[1]s\n+++ b/%[1]s\n@@ -1 +1 @@\n-a\n+b\n", name)
	}
	return b.String()
}

func TestBriefCapsTheLookAtList(t *testing.T) {
	patch := manyPackages(12)
	testcases := []struct {
		name      string
		args      []string
		listed    int
		remainder string
	}{
		{"default", []string{"summary"}, 10, "  +7 more, use --all\n"},
		{"all", []string{"summary", "--all"}, 12, ""},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			got := run(t, patch, tc.args...).stdout
			if n := strings.Count(got, "code changed, no test changed"); n != tc.listed {
				t.Errorf("%d facts listed, want %d:\n%s", n, tc.listed, got)
			}
			if has := strings.Contains(got, "more, use --all"); has != (tc.remainder != "") || !strings.Contains(got, tc.remainder) {
				t.Errorf("remainder line wrong:\n%s", got)
			}
		})
	}
	var doc struct {
		Results struct{ LookAt []struct{ Fact, Path string } }
	}
	if err := json.Unmarshal([]byte(run(t, patch, "summary", "--json").stdout), &doc); err != nil {
		t.Fatal(err)
	}
	if n := len(doc.Results.LookAt); n != 17 || doc.Results.LookAt[0].Fact != "untested" || doc.Results.LookAt[0].Path != "pkg00/" {
		t.Errorf("lookAt has %d entries: %+v", n, doc.Results.LookAt)
	}
}

func TestInsecureCompiledDirIsIgnoredWithAWarning(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("permission bits do not apply")
	}
	r := fixture(t)
	parent := filepath.Join(t.TempDir(), "review")
	dir := filepath.Join(parent, "code")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o777); err != nil {
		t.Fatal(err)
	}
	got := runDeps(t, app.Deps{Stdin: strings.NewReader(""), Dir: r.dir, CompiledDir: dir}, "summary", "main..feature")
	if got.code != 0 || !strings.Contains(got.stderr, "warning: compiled code cache ignored") {
		t.Errorf("code %d, stderr %q", got.code, got.stderr)
	}
	if want := runDeps(t, app.Deps{Stdin: strings.NewReader(""), Dir: r.dir}, "summary", "main..feature"); got.stdout != want.stdout {
		t.Errorf("output differs without the cache:\n%s\nvs\n%s", got.stdout, want.stdout)
	}
}
