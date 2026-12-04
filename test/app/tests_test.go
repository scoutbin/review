package app_test

import (
	"slices"
	"strings"
	"testing"
)

func newFilePatch(path string) string {
	return "diff --git a/" + path + " b/" + path + "\nnew file mode 100644\nindex 0000000..1111111\n--- /dev/null\n+++ b/" + path + "\n@@ -0,0 +1 @@\n+package x\n"
}

func TestUntestedAndTestCountsOfARange(t *testing.T) {
	goTest := func(imp string) string {
		return "package x_test\n\nimport \"" + imp + "\"\n\nvar _ = x.F\n"
	}
	testcases := []struct {
		name string
		// base is committed first, then files are written over it and gone removed.
		base         map[string]string
		files        map[string]string
		gone         []string
		wantUntested []string
		wantTests    string
	}{
		{"go test imports the package", nil, map[string]string{
			"lang/x/x.go":         "package x\n",
			"test/lang/x_test.go": goTest("example.com/m/lang/x"),
		}, nil, nil, "tests: 1 test file changed alongside 1 other file"},
		{"go test imports another package", nil, map[string]string{
			"lang/x/x.go":         "package x\n",
			"test/lang/x_test.go": goTest("example.com/m/lang/y"),
		}, nil, []string{"lang/x/"}, "tests: 1 test file changed alongside 1 other file"},
		{"go import matches whole segments", nil, map[string]string{
			"x/x.go":         "package x\n",
			"test/x_test.go": goTest("example.com/m/lang/xx"),
		}, nil, []string{"x/"}, "tests: 1 test file changed alongside 1 other file"},
		{"ts test imports a file", nil, map[string]string{
			"src/index.ts":    "export const a = 1\n",
			"tests/a.test.ts": "import { a } from \"../src/index\"\nconsole.log(a)\n",
		}, nil, nil, "tests: 1 test file changed alongside 1 other file"},
		{"ts test imports a directory", nil, map[string]string{
			"src/index.ts":    "export const a = 1\n",
			"tests/a.test.ts": "import { a } from \"../src\"\nconsole.log(a)\n",
		}, nil, nil, "tests: 1 test file changed alongside 1 other file"},
		{"ts test imports a sibling directory and a package", nil, map[string]string{
			"src/index.ts":    "export const a = 1\n",
			"tests/a.test.ts": "import { b } from \"../other/b\"\nimport { c } from \"src\"\nconsole.log(b, c)\n",
		}, nil, []string{"src/"}, "tests: 1 test file changed alongside 1 other file"},
		{"python test imports the package", nil, map[string]string{
			"pkg/sub/mod.py":    "x = 1\n",
			"tests/test_mod.py": "import pkg.sub\n\nprint(pkg.sub)\n",
		}, nil, nil, "tests: 1 test file changed alongside 1 other file"},
		{"python test imports a module of the package", nil, map[string]string{
			"src/pkg/sub/mod.py": "x = 1\n",
			"tests/test_mod.py":  "from pkg.sub.mod import x\n\nprint(x)\n",
		}, nil, nil, "tests: 1 test file changed alongside 1 other file"},
		{"python test imports a relative package", nil, map[string]string{
			"pkg/sub/mod.py":      "x = 1\n",
			"pkg/tests/test_a.py": "from ..sub import mod\n\nprint(mod)\n",
		}, nil, nil, "tests: 1 test file changed alongside 1 other file"},
		{"python test imports another package", nil, map[string]string{
			"pkg/sub/mod.py":    "x = 1\n",
			"tests/test_mod.py": "import pkg.other\n\nprint(pkg.other)\n",
		}, nil, []string{"pkg/sub/"}, "tests: 1 test file changed alongside 1 other file"},
		{"the path rule still covers", nil, map[string]string{
			"internal/app/app.go":      "package app\n",
			"internal/app/app_test.go": "package app\n",
		}, nil, nil, "tests: 1 test file changed alongside 1 other file"},
		{"examples are not listed", nil, map[string]string{
			"examples/demo/main.go": "package main\n",
			"sdk/example/main.go":   "package main\n",
			"lib/lib.go":            "package lib\n",
		}, nil, []string{"lib/"}, "tests: no test file changed (3 other files)"},
		{"deleted tests count as deleted and cover nothing", map[string]string{
			"old_test.go":       "package a\n",
			"test/gone_test.go": "package a\n",
			"test/log.txt":      "x\n",
		}, map[string]string{
			"a/a.go":             "package a\n",
			"test/x/new_test.go": goTest("example.com/m/b"),
		}, []string{"old_test.go", "test/gone_test.go", "test/log.txt"}, []string{"a/"},
			"tests: 1 test file changed, 2 deleted, alongside 1 other file"},
		{"only deleted tests", map[string]string{"a_test.go": "package a\n"}, map[string]string{
			"a.go": "package a\n",
		}, []string{"a_test.go"}, []string{"./"}, "tests: 0 test files changed, 1 deleted, alongside 1 other file"},
		{"files without a language in test dirs are not counted", nil, map[string]string{
			"tests/data.json":       "{}\n",
			"test/fixtures/run.log": "x\n",
			"docs/guide.md":         "x\n",
		}, nil, nil, "tests: no test file changed (1 other file)"},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			r := newRepo(t, "main")
			r.write("go.mod", "module example.com/m\n")
			for p, c := range tc.base {
				r.write(p, c)
			}
			for p := range tc.files {
				if _, ok := tc.base[p]; !ok {
					r.write(p, "")
				}
			}
			r.commit("c1")
			for p, c := range tc.files {
				r.write(p, c)
			}
			for _, p := range tc.gone {
				r.git("rm", "-q", "-f", p)
			}
			r.commit("c2")
			got := r.run(t, "summary", "--all", "HEAD~1..HEAD")
			if got.code != 0 {
				t.Fatalf("code %d: %s", got.code, got.stderr)
			}
			untested, tests := briefLines(got.stdout)
			if !slices.Equal(untested, tc.wantUntested) {
				t.Errorf("untested = %q, want %q\n%s", untested, tc.wantUntested, got.stdout)
			}
			if tests != tc.wantTests {
				t.Errorf("tests line = %q, want %q", tests, tc.wantTests)
			}
		})
	}
}

func TestUntestedOfAPatchFollowsThePathRule(t *testing.T) {
	testcases := []struct {
		name  string
		paths []string
		want  []string
	}{
		{"a test of another directory does not cover, whatever it imports", []string{"lang/x/x.go", "test/x_test.go"}, []string{"lang/x/"}},
		{"a mirrored test dir covers", []string{"lang/x/x.go", "test/lang/x/x_test.go"}, nil},
		{"examples are not listed", []string{"examples/demo/x.go"}, nil},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			var patch strings.Builder
			for _, p := range tc.paths {
				patch.WriteString(newFilePatch(p))
			}
			got := run(t, patch.String(), "summary", "--all")
			if got.code != 0 {
				t.Fatalf("code %d: %s", got.code, got.stderr)
			}
			if untested, _ := briefLines(got.stdout); !slices.Equal(untested, tc.want) {
				t.Errorf("untested = %q, want %q\n%s", untested, tc.want, got.stdout)
			}
		})
	}
}

// briefLines returns the directories of the untested facts and the tests line.
func briefLines(out string) (untested []string, tests string) {
	for _, l := range strings.Split(out, "\n") {
		switch {
		case strings.HasSuffix(l, "code changed, no test changed"):
			untested = append(untested, strings.Fields(l)[0])
		case strings.HasPrefix(l, "tests: "):
			tests = l
		}
	}
	return untested, tests
}
