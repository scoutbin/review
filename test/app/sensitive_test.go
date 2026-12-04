package app_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

// sensitiveFacts lists the sensitive files of a summary document as
// "path status kinds: detail", and returns its skipped paths too.
func sensitiveFacts(t testing.TB, out string) (facts, skipped []string) {
	t.Helper()
	var doc struct {
		SkippedFiles []struct{ Path string }
		Results      struct {
			Sensitive []struct {
				Path, OldPath, Status string
				Kinds                 []string
			}
			LookAt []struct{ Fact, Path, Detail string }
		}
	}
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	details := map[string]string{}
	for _, f := range doc.Results.LookAt {
		if f.Fact == "sensitive" {
			details[f.Path] = f.Detail
		}
	}
	for _, s := range doc.Results.Sensitive {
		path := s.Path
		if s.OldPath != "" {
			path = s.OldPath + " -> " + s.Path
		}
		facts = append(facts, path+" "+s.Status+" "+strings.Join(s.Kinds, "+")+": "+details[s.Path])
	}
	for _, f := range doc.SkippedFiles {
		skipped = append(skipped, f.Path)
	}
	return facts, skipped
}

func TestSensitiveFactsOfARangeAndOfItsPatch(t *testing.T) {
	testcases := []struct {
		name   string
		base   map[string]string
		change func(r *repo)
		// indexed says the change is staged already, which a commit of the whole tree would undo.
		indexed bool
		want    []string
		skipped []string
		line    string
	}{
		{"plain change", map[string]string{"main.go": "package a\n"}, func(r *repo) {
			r.write("main.go", "package a\n\nvar X = 1\n")
		}, false, nil, nil, "sensitive: none"},
		{"every path kind", map[string]string{
			"go.mod": "module a\n", ".github/workflows/ci.yml": "on: push\n", "Makefile": "all:\n", "CODEOWNERS": "* @a\n",
		}, func(r *repo) {
			r.write("go.mod", "module b\n")
			r.write(".github/workflows/ci.yml", "on: pull_request\n")
			r.write("Makefile", "all:\n\ttrue\n")
			r.write("CODEOWNERS", "* @b\n")
		}, false, []string{
			".github/workflows/ci.yml modified ci: ci file, modified",
			"CODEOWNERS modified governance: governance file, modified",
			"Makefile modified build: build file, modified",
			"go.mod modified dependency: dependency file, modified",
		}, nil, "sensitive: 4 files (1 dependency, 1 ci, 1 build, 1 governance)"},
		{"skipped lockfile", map[string]string{"Gemfile.lock": "a\n"}, func(r *repo) {
			r.write("Gemfile.lock", "a\nb\n")
		}, false, []string{"Gemfile.lock modified dependency: dependency file, modified"}, []string{"Gemfile.lock"}, "sensitive: 1 file (1 dependency)"},
		{"manifests under vendor and in a package", map[string]string{"main.go": "package a\n"}, func(r *repo) {
			r.write("vendor/x/go.mod", "module x\n")
			r.write("web/package.json", "{}\n")
		}, false, []string{
			"vendor/x/go.mod added dependency: dependency file, added",
			"web/package.json added dependency: dependency file, added",
		}, []string{"vendor/x/go.mod"}, "sensitive: 2 files (2 dependency)"},
		{"rename from a sensitive path", map[string]string{"go.mod": "module a\n\ngo 1.22\n"}, func(r *repo) {
			r.git("mv", "go.mod", "deps.txt")
		}, false, []string{"go.mod -> deps.txt renamed dependency: dependency file, renamed"}, nil, "sensitive: 1 file (1 dependency)"},
		{"deleted workflow", map[string]string{".github/workflows/ci.yml": "on: push\n"}, func(r *repo) {
			r.git("rm", "-q", ".github/workflows/ci.yml")
		}, false, []string{".github/workflows/ci.yml deleted ci: ci file, deleted"}, nil, "sensitive: 1 file (1 ci)"},
		{"executable bit added", map[string]string{"tool.sh": "echo 1\n"}, func(r *repo) {
			r.makeExecutable("tool.sh")
		}, false, []string{"tool.sh mode mode: mode 100644 -> 100755"}, nil, "sensitive: 1 file (1 mode)"},
		{"symlink added", map[string]string{"main.go": "package a\n"}, func(r *repo) {
			r.symlink("main.go", "link")
		}, false, []string{"link added symlink: symlink, added"}, nil, "sensitive: 1 file (1 symlink)"},
		{"submodule added", map[string]string{"main.go": "package a\n"}, func(r *repo) {
			r.git("update-index", "--add", "--cacheinfo", "160000,"+r.git("rev-parse", "HEAD")+",lib")
		}, true, []string{"lib added submodule: submodule, added"}, nil, "sensitive: 1 file (1 submodule)"},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			r := newRepo(t, "main")
			for p, content := range tc.base {
				r.write(p, content)
			}
			r.commit("c1")
			r.git("checkout", "-q", "-b", "feature")
			tc.change(r)
			if tc.indexed {
				r.git("commit", "-q", "-m", "c2")
			} else {
				r.commit("c2")
			}
			fromRepo := r.run(t, "summary", "--json", "main..feature")
			patch := r.git("diff", "main", "feature") + "\n"
			fromPatch := run(t, patch, "summary", "--json")
			if fromRepo.code != 0 || fromPatch.code != 0 {
				t.Fatalf("codes %d, %d: %s %s", fromRepo.code, fromPatch.code, fromRepo.stderr, fromPatch.stderr)
			}
			for name, out := range map[string]string{"range": fromRepo.stdout, "patch": fromPatch.stdout} {
				facts, skipped := sensitiveFacts(t, out)
				// A range reads the manifests and workflows too, and these have no change.
				for i := range facts {
					facts[i] = strings.TrimSuffix(strings.TrimSuffix(facts[i], ": no dependency changes"), ": no findings")
				}
				if !slices.Equal(facts, tc.want) || !slices.Equal(skipped, tc.skipped) {
					t.Errorf("%s: facts %q, skipped %q, want %q, %q", name, facts, skipped, tc.want, tc.skipped)
				}
			}
			for name, got := range map[string]result{
				"range": r.run(t, "summary", "main..feature"),
				"patch": run(t, patch, "summary"),
			} {
				if !strings.Contains(got.stdout, "\n"+tc.line+"\n") {
					t.Errorf("%s summary lacks %q:\n%s", name, tc.line, got.stdout)
				}
			}
		})
	}
}

func TestSensitiveFactOfUntrackedAndOnlySkippedFiles(t *testing.T) {
	r := newRepo(t, "main")
	r.write("main.go", "package a\n")
	r.commit("c1")
	r.write("Dockerfile", "FROM scratch\n")
	got := r.run(t, "summary", "--uncommitted").stdout
	for _, want := range []string{"  Dockerfile  untracked, not in git\n  Dockerfile  build file, added\n", "\nsensitive: 1 file (1 build)\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("summary lacks %q:\n%s", want, got)
		}
	}

	onlyLockfile := "diff --git a/go.sum b/go.sum\n--- a/go.sum\n+++ b/go.sum\n@@ -1 +1 @@\n-a\n+b\n"
	got = run(t, onlyLockfile, "summary").stdout
	for _, want := range []string{"skipped: 1 lockfile", "  go.sum  dependency file, modified\n", "\nsensitive: 1 file (1 dependency)\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("summary of a lockfile lacks %q:\n%s", want, got)
		}
	}
}
