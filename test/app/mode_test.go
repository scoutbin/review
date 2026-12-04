package app_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// makeExecutable sets the executable bit. Windows has no such bit on disk, so
// git is told directly and records the mode in the index.
func (r *repo) makeExecutable(path string) {
	r.t.Helper()
	if runtime.GOOS == "windows" {
		r.git("add", "--chmod=+x", path)
		return
	}
	if err := os.Chmod(filepath.Join(r.dir, path), 0o755); err != nil {
		r.t.Fatal(err)
	}
}

func (r *repo) symlink(target, path string) {
	r.t.Helper()
	if err := os.Symlink(target, filepath.Join(r.dir, path)); err != nil {
		r.t.Skipf("no symlinks: %v", err)
	}
}

type jsonFile struct {
	Path, Status, OldMode, NewMode string
}

func jsonFiles(t testing.TB, out string) []jsonFile {
	t.Helper()
	var doc struct{ Results struct{ Files []jsonFile } }
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatal(err)
	}
	return doc.Results.Files
}

func TestModesAreShown(t *testing.T) {
	testcases := []struct {
		name    string
		setup   func(r *repo)
		text    string
		summary string
		file    jsonFile
	}{
		{"added executable", func(r *repo) {
			r.write("run.sh", "#!/bin/sh\n")
			r.makeExecutable("run.sh")
		}, "run.sh (added, executable)\n", "  run.sh (executable)", jsonFile{"run.sh", "added", "", "100755"}},
		{"added symlink", func(r *repo) {
			r.symlink("/etc/passwd", "link")
		}, "link (added, symlink)\n@@ +1 @@\n+/etc/passwd\n\\ No newline at end of file\n", "  link (symlink)", jsonFile{"link", "added", "", "120000"}},
		{"mode only", func(r *repo) {
			r.makeExecutable("tool.sh")
		}, "tool.sh (mode 100644 -> 100755)\n", "  tool.sh (mode 100644 -> 100755)", jsonFile{"tool.sh", "mode", "100644", "100755"}},
		{"mode and content", func(r *repo) {
			r.write("tool.sh", "echo 2\n")
			r.makeExecutable("tool.sh")
		}, "tool.sh (modified, mode 100644 -> 100755)\n@@ -1 +1 @@\n-echo 1\n+echo 2\n", "  tool.sh (mode 100644 -> 100755) +1 -1", jsonFile{"tool.sh", "modified", "100644", "100755"}},
		{"type change", func(r *repo) {
			if err := os.Remove(filepath.Join(r.dir, "tool.sh")); err != nil {
				r.t.Fatal(err)
			}
			r.symlink("/etc/passwd", "tool.sh")
		}, "tool.sh (deleted, 1 line)\ntool.sh (added, symlink)\n", "  tool.sh (symlink)", jsonFile{"tool.sh", "added", "", "120000"}},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			r := newRepo(t, "main")
			r.write("tool.sh", "echo 1\n")
			r.commit("c1")
			tc.setup(r)
			r.git("add", "-A")
			patch := r.git("diff", "--cached") + "\n"

			fromRepo, fromPatch := r.run(t, "diff", "--staged"), run(t, patch, "diff")
			if !strings.Contains(fromPatch.stdout, tc.text) || body(fromRepo.stdout) != body(fromPatch.stdout) {
				t.Errorf("diff of the patch:\n%s\nwant %q, and the diff of the repo:\n%s", fromPatch.stdout, tc.text, fromRepo.stdout)
			}
			for name, out := range map[string]result{
				"repo":  r.run(t, "summary", "--all", "--staged"),
				"patch": run(t, patch, "summary", "--all"),
			} {
				if !strings.Contains(out.stdout, tc.summary) {
					t.Errorf("%s summary lacks %q:\n%s", name, tc.summary, out.stdout)
				}
			}
			for name, out := range map[string]string{
				"repo diff":     r.run(t, "diff", "--json", "--staged").stdout,
				"patch diff":    run(t, patch, "diff", "--json").stdout,
				"repo summary":  r.run(t, "summary", "--json", "--staged").stdout,
				"patch summary": run(t, patch, "summary", "--json").stdout,
			} {
				if !containsFile(jsonFiles(t, out), tc.file) {
					t.Errorf("%s json lacks %+v in %s", name, tc.file, out)
				}
			}
		})
	}
}

func containsFile(files []jsonFile, want jsonFile) bool {
	for _, f := range files {
		if f == want {
			return true
		}
	}
	return false
}

func TestModeChangeOfTypeInAPatch(t *testing.T) {
	patch := "diff --git a/f b/f\nold mode 100644\nnew mode 120000\nindex 1..2\n--- a/f\n+++ b/f\n@@ -1 +1 @@\n-x\n+/etc/passwd\n\\ No newline at end of file\n"
	got := run(t, patch, "diff").stdout
	for _, want := range []string{"f (modified, mode 100644 -> 120000)\n", "+/etc/passwd\n\\ No newline at end of file\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("diff lacks %q:\n%s", want, got)
		}
	}
}

func TestNoNewlineMarker(t *testing.T) {
	const marker = "\\ No newline at end of file\n"
	testcases := []struct {
		name          string
		before, after string
		text          string
		removed       bool
		added         bool
	}{
		{"newline added", "x", "x\n", "@@ -1 +1 @@\n-x\n" + marker + "+x\n", true, false},
		{"newline removed", "x\n", "x", "@@ -1 +1 @@\n-x\n+x\n" + marker, false, true},
		{"last line changed", "1\n2", "1\n3", "@@ -1,2 +1,2 @@\n 1\n-2\n" + marker + "+3\n" + marker, true, true},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			r := newRepo(t, "main")
			r.write("f.txt", tc.before)
			r.commit("c1")
			r.write("f.txt", tc.after)
			r.git("add", "-A")
			patch := r.git("diff", "--cached") + "\n"

			type doc struct {
				Results struct {
					Files []struct {
						Hunks []struct {
							Lines []struct {
								Kind      string
								NoNewline bool
							}
						}
					}
				}
			}
			for name, out := range map[string]result{
				"repo":  r.run(t, "diff", "--staged"),
				"patch": run(t, patch, "diff"),
			} {
				if !strings.HasSuffix(out.stdout, "f.txt (modified)\n"+tc.text) {
					t.Errorf("%s text:\n%s\nwant to end with:\n%s", name, out.stdout, tc.text)
				}
			}
			for name, out := range map[string]result{
				"repo":  r.run(t, "diff", "--json", "--staged"),
				"patch": run(t, patch, "diff", "--json"),
			} {
				var d doc
				if err := json.Unmarshal([]byte(out.stdout), &d); err != nil {
					t.Fatal(err)
				}
				var removed, added bool
				for _, l := range d.Results.Files[0].Hunks[0].Lines {
					if l.Kind == "added" {
						added = l.NoNewline
					} else {
						removed = l.NoNewline
					}
				}
				if removed != tc.removed || added != tc.added {
					t.Errorf("%s json noNewline removed %v added %v, want %v %v:\n%s", name, removed, added, tc.removed, tc.added, out.stdout)
				}
			}
		})
	}
}

func TestInvisibleCharactersAreEscaped(t *testing.T) {
	testcases := []struct {
		name string
		char string
		want string
	}{
		{"zero width space", "\u200b", `\u200b`},
		{"tag character", "\U000e0041", `\U000e0041`},
		{"byte order mark", "\ufeff", `\ufeff`},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			quoted := new(strings.Builder)
			for _, b := range []byte(tc.char) {
				fmt.Fprintf(quoted, `\%03o`, b)
			}
			p := `a` + quoted.String() + `b.txt`
			patch := fmt.Sprintf("diff --git \"a/%[1]s\" \"b/%[1]s\"\n--- \"a/%[1]s\"\n+++ \"b/%[1]s\"\n@@ -1 +1 @@ ctx%[2]s\n-old%[2]s\n+new%[2]s\n", p, tc.char)
			for _, args := range [][]string{{"diff"}, {"summary", "--all"}} {
				got := run(t, patch, args...).stdout
				if strings.Contains(got, tc.char) {
					t.Errorf("%v output has the raw character: %q", args, got)
				}
				if !strings.Contains(got, "a"+tc.want+"b.txt") {
					t.Errorf("%v output lacks the escaped path: %q", args, got)
				}
			}
			got := run(t, patch, "diff").stdout
			for _, want := range []string{"+new" + tc.want + "\n", "-old" + tc.want + "\n", "@@ -1 +1 @@ ctx" + tc.want + "\n"} {
				if !strings.Contains(got, want) {
					t.Errorf("diff lacks %q:\n%s", want, got)
				}
			}
			if got := run(t, patch, "diff", "--json").stdout; !strings.Contains(got, tc.char) {
				t.Errorf("json does not keep the character: %q", got)
			}
		})
	}
}
