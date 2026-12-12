package app_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/scoutbin/review/internal/app"
)

// hangingGit puts a git first on PATH that sleeps for the commands whose
// arguments hold hang, and runs the real git for the rest.
func hangingGit(t testing.TB, hang string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake git is a shell script")
	}
	real, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git is not installed")
	}
	dir := t.TempDir()
	script := "#!/bin/sh\ncase \" $* \" in\n*' " + hang + " '*) exec sleep 60;;\nesac\nexec '" + real + "' \"$@\"\n"
	if err := os.WriteFile(filepath.Join(dir, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func TestHungGitIsCutOffAtTheTimeout(t *testing.T) {
	testcases := []struct {
		name string
		hang string
		want string
	}{
		{"ref lookup", "rev-parse", "git rev-parse: timed out after"},
		{"diff", "diff", "git diff: timed out after"},
		{"object reader", "--batch", "git cat-file: timed out after"},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			r := newRepo(t, "main")
			r.write("a.go", "package a\n\nfunc A() {}\n")
			r.commit("c1")
			r.write("a.go", "package a\n\nfunc A() {}\n\nfunc B() {}\n")
			r.commit("c2")
			hangingGit(t, tc.hang)
			start := time.Now()
			got := runDeps(t, app.Deps{Dir: r.dir, Timeout: 3 * time.Second}, "diff", "HEAD~1..HEAD")
			if elapsed := time.Since(start); elapsed > 20*time.Second {
				t.Errorf("took %s, the hung git was not cut off", elapsed)
			}
			if got.code != 2 || !strings.Contains(got.stderr, tc.want) {
				t.Errorf("code %d stderr %q, want code 2 and stderr containing %q", got.code, got.stderr, tc.want)
			}
		})
	}
}
