package app_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/scoutbin/review/internal/app"
)

// scopeFixture has one commit and, on top of it, a file that is only staged
// (b.go), one that is only modified (c.go), one that is staged and then
// modified further (d.go), and one that is untracked (n.go).
func scopeFixture(t testing.TB) *repo {
	r := newRepo(t, "main")
	for _, name := range []string{"a", "b", "c", "d"} {
		r.write(name+".go", "package a\n\nfunc "+strings.ToUpper(name)+"() {}\n")
	}
	r.commit("c1")
	r.write("b.go", "package a\n\nfunc B() {}\n\nfunc B2() {}\n")
	r.write("d.go", "package a\n\nfunc D() {}\n\nfunc D1() {}\n")
	r.git("add", "b.go", "d.go")
	r.write("c.go", "package a\n\nfunc C() {}\n\nfunc C2() {}\n")
	r.write("d.go", "package a\n\nfunc D() {}\n\nfunc D1() {}\n\nfunc D2() {}\n")
	r.write("n.go", "package a\n\nfunc N() {}\n")
	return r
}

func TestLocalScopes(t *testing.T) {
	r := scopeFixture(t)
	head := r.sha7("HEAD")
	testcases := []struct {
		name   string
		flag   string
		header string
		files  string
		lookAt []string
	}{
		{"uncommitted", "--uncommitted", "review HEAD..working tree (uncommitted, base " + head + ")",
			"4 files", []string{"n.go  untracked, not in git", "function B2  exported, added", "function C2  exported, added", "function D1  exported, added", "function D2  exported, added"}},
		{"staged", "--staged", "review HEAD..index (staged, base " + head + ")",
			"2 files", []string{"function B2  exported, added", "function D1  exported, added"}},
		{"unstaged", "--unstaged", "review index..working tree (unstaged)",
			"3 files", []string{"n.go  untracked, not in git", "function C2  exported, added", "function D2  exported, added"}},
	}
	absent := map[string][]string{
		"--uncommitted": nil,
		"--staged":      {"C2", "D2", "n.go"},
		"--unstaged":    {"B2", "D1"},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			got := r.run(t, "summary", "--all", tc.flag)
			if got.code != 0 || got.stderr != "" {
				t.Fatalf("code %d, stderr %q\n%s", got.code, got.stderr, got.stdout)
			}
			if header, _, _ := strings.Cut(got.stdout, "\n"); header != tc.header {
				t.Errorf("header %q, want %q", header, tc.header)
			}
			if !strings.Contains(got.stdout, "\n"+tc.files+", ") {
				t.Errorf("want %s:\n%s", tc.files, got.stdout)
			}
			for _, want := range tc.lookAt {
				if !strings.Contains(columns(got.stdout), want) {
					t.Errorf("summary lacks %q:\n%s", want, got.stdout)
				}
			}
			for _, unwanted := range absent[tc.flag] {
				if strings.Contains(got.stdout, unwanted) {
					t.Errorf("summary has %q:\n%s", unwanted, got.stdout)
				}
			}
			if again := r.run(t, "summary", "--all", tc.flag); again != got {
				t.Errorf("a second run differs:\n%s\nvs\n%s", again.stdout, got.stdout)
			}
		})
	}
}

func TestLocalScopesDiffOfAFileStagedAndModified(t *testing.T) {
	r := scopeFixture(t)
	testcases := []struct {
		flag string
		want string
	}{
		{"--uncommitted", "d.go (modified)\n@@ -3 +3,2 @@ package a\n func D() {}\n+\n@@ +6 @@\n+\nadded function D1()\n@@ +5 @@\n+func D1() {}\nadded function D2()\n@@ +7 @@\n+func D2() {}\n"},
		{"--staged", "d.go (modified)\n@@ -3 +3,2 @@ package a\n func D() {}\n+\nadded function D1()\n@@ +5 @@\n+func D1() {}\n"},
		{"--unstaged", "d.go (modified)\n@@ -5 +5,2 @@ func D() {}\n func D1() {}\n+\nadded function D2()\n@@ +7 @@\n+func D2() {}\n"},
	}
	for _, tc := range testcases {
		t.Run(tc.flag, func(t *testing.T) {
			got := r.run(t, "diff", tc.flag)
			if got.code != 0 || !strings.Contains(got.stdout, tc.want) {
				t.Errorf("code %d, stdout lacks %q:\n%s%s", got.code, tc.want, got.stdout, got.stderr)
			}
		})
	}
}

func TestLocalScopesJSON(t *testing.T) {
	r := scopeFixture(t)
	head := r.git("rev-parse", "HEAD")
	testcases := []struct {
		args        []string
		scope       string
		base        string
		workingTree bool
	}{
		{nil, "branch", head, true},
		{[]string{"--uncommitted"}, "uncommitted", head, true},
		{[]string{"--staged"}, "staged", head, false},
		{[]string{"--unstaged"}, "unstaged", "", true},
		{[]string{"HEAD..HEAD"}, "commits", head, false},
	}
	for _, tc := range testcases {
		t.Run(tc.scope, func(t *testing.T) {
			for _, cmd := range []string{"diff", "summary"} {
				got := r.run(t, append([]string{cmd, "--json"}, tc.args...)...)
				var doc struct {
					Range struct {
						Scope, Base, Head string
						WorkingTree       bool
					}
				}
				if err := json.Unmarshal([]byte(got.stdout), &doc); err != nil {
					t.Fatalf("%s: %v\n%s", cmd, err, got.stdout)
				}
				want := doc
				want.Range.Scope, want.Range.Base, want.Range.Head, want.Range.WorkingTree = tc.scope, tc.base, head, tc.workingTree
				if doc != want {
					t.Errorf("%s: range %+v, want %+v", cmd, doc.Range, want.Range)
				}
			}
		})
	}
	var doc struct {
		Results struct {
			LookAt []struct{ Fact, Path string }
		}
	}
	if err := json.Unmarshal([]byte(r.run(t, "summary", "--json", "--unstaged").stdout), &doc); err != nil {
		t.Fatal(err)
	}
	if got := doc.Results.LookAt[0]; got.Fact != "untracked" || got.Path != "n.go" {
		t.Errorf("first fact %+v, want untracked n.go", got)
	}
}

func TestLocalScopesInARepositoryWithoutCommits(t *testing.T) {
	r := newRepo(t, "main")
	r.write("a.go", "package a\n\nfunc A() {}\n")
	r.write("n.go", "package a\n")
	r.git("add", "a.go")
	testcases := []struct {
		flag   string
		header string
		want   string
		not    string
	}{
		{"--staged", "review HEAD..index (staged, no commits yet)", "1 file, 1 symbol changed", "n.go"},
		{"--uncommitted", "review HEAD..working tree (uncommitted, no commits yet)", "2 files, 1 symbol changed", ""},
		{"--unstaged", "review index..working tree (unstaged)", "1 file, 0 symbols changed", "a.go"},
	}
	for _, tc := range testcases {
		t.Run(tc.flag, func(t *testing.T) {
			got := r.run(t, "summary", "--all", tc.flag)
			if got.code != 0 || got.stderr != "" {
				t.Fatalf("code %d, stderr %q\n%s", got.code, got.stderr, got.stdout)
			}
			if header, _, _ := strings.Cut(got.stdout, "\n"); header != tc.header {
				t.Errorf("header %q, want %q", header, tc.header)
			}
			if !strings.Contains(got.stdout, tc.want) || (tc.not != "" && strings.Contains(got.stdout, tc.not)) {
				t.Errorf("want %q without %q:\n%s", tc.want, tc.not, got.stdout)
			}
		})
	}
	if got := r.run(t, "diff", "--json", "--staged"); !strings.Contains(got.stdout, `"base":""`) || !strings.Contains(got.stdout, `"head":""`) {
		t.Errorf("base and head are not empty:\n%s", got.stdout)
	}
}

func TestLocalScopeUsageErrors(t *testing.T) {
	r := scopeFixture(t)
	testcases := []struct {
		name string
		args []string
		want string
	}{
		{"two scopes", []string{"--staged", "--unstaged"}, "cannot be combined"},
		{"three scopes", []string{"--staged", "--unstaged", "--uncommitted"}, "cannot be combined"},
		{"a range", []string{"--staged", "HEAD..HEAD"}, "--staged does not apply to a range"},
		{"stdin as the range", []string{"--uncommitted", "-"}, "--uncommitted does not apply to a range"},
	}
	for _, tc := range testcases {
		for _, cmd := range []string{"summary", "diff"} {
			t.Run(tc.name+" "+cmd, func(t *testing.T) {
				got := runDeps(t, app.Deps{Stdin: iotest.ErrReader(os.ErrClosed), Dir: r.dir}, append([]string{cmd, "--json"}, tc.args...)...)
				var doc struct {
					Error struct{ Code, Message string }
				}
				if err := json.Unmarshal([]byte(got.stdout), &doc); err != nil {
					t.Fatalf("%v\n%s", err, got.stdout)
				}
				if got.code != 2 || doc.Error.Code != "usage" || !strings.Contains(doc.Error.Message, tc.want) {
					t.Errorf("code %d, error %+v, want usage %q", got.code, doc.Error, tc.want)
				}
			})
		}
	}
}

func TestRepositoryFlagsIgnoreAPipedStdin(t *testing.T) {
	r := scopeFixture(t)
	testcases := []struct {
		name string
		args []string
	}{
		{"scope flag", []string{"--unstaged"}},
		{"root flag", []string{"--root", r.dir}},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			got := runDeps(t, app.Deps{Stdin: iotest.ErrReader(os.ErrClosed), StdinPatch: true, Dir: r.dir}, append([]string{"summary"}, tc.args...)...)
			if got.code != 0 || strings.Contains(got.stdout, "patch from stdin") {
				t.Fatalf("code %d, stderr %q, want the repository read\n%s", got.code, got.stderr, got.stdout)
			}
		})
	}
}

func TestLocalScopesLeaveTheRepositoryAlone(t *testing.T) {
	r := scopeFixture(t)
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
		return b.String() + fi.ModTime().String() + r.git("--no-optional-locks", "status", "--porcelain=v1", "--untracked-files=all") +
			r.git("count-objects", "-v")
	}
	before := snapshot()
	for _, flag := range []string{"--uncommitted", "--staged", "--unstaged"} {
		for _, cmd := range []string{"diff", "summary"} {
			if got := r.run(t, cmd, flag); got.code != 0 {
				t.Fatalf("%s %s: code %d: %s", cmd, flag, got.code, got.stderr)
			}
		}
	}
	if snapshot() != before {
		t.Error("review changed the index or the repository state")
	}
	if _, err := os.Lstat(filepath.Join(r.dir, ".git", "index.lock")); err == nil {
		t.Error("an index lock was left behind")
	}
}
