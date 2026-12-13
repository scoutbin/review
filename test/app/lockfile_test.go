package app_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

const (
	goSumBase = "a.example/gone v1.0.0 h1:A=\na.example/up v1.0.0 h1:B=\na.example/up v1.0.0/go.mod h1:C=\na.example/rehash v1.0.0 h1:D=\n"
	goSumHead = "a.example/up v1.1.0 h1:B2=\na.example/up v1.1.0/go.mod h1:C2=\na.example/rehash v1.0.0 h1:D2=\na.example/new v0.1.0 h1:E=\n"

	npmLockBase = `{"lockfileVersion":3,"packages":{"":{},"node_modules/a":{"version":"1.0.0","resolved":"https://registry.npmjs.org/a/-/a-1.0.0.tgz","integrity":"sha512-A"}}}`
	npmLockHead = `{"lockfileVersion":3,"packages":{"":{},"node_modules/a":{"version":"1.0.0","resolved":"https://registry.npmjs.org/a/-/a-1.0.0.tgz","integrity":"sha512-A2"},` +
		`"node_modules/b":{"version":"2.0.0","resolved":"https://npm.corp.example/b/-/b-2.0.0.tgz","integrity":"sha512-B"},` +
		`"node_modules/c":{"version":"1.0.0","resolved":"git+https://github.com/o/c.git#abc"}}}`
)

// squash collapses the column padding of the brief.
func squash(s string) string { return strings.Join(strings.Fields(s), " ") }

func TestLockfileChangesOfARange(t *testing.T) {
	testcases := []struct {
		name       string
		base, head map[string]string
		lines      []string
		all        []string
		absent     []string
	}{
		{"go.sum with its go.mod", map[string]string{"go.mod": "module a\n", "go.sum": goSumBase}, map[string]string{"go.mod": "module a\n\ngo 1.23\n", "go.sum": goSumHead},
			[]string{
				"  go.sum  dependency file, modified: 1 added, 1 removed, 2 changed, 1 go.mod line\n",
				"  go.sum  a.example/rehash  locked, integrity changed, same version: v1.0.0\n",
			},
			[]string{
				"dependencies: go.sum\n",
				"  go.mod  a.example/up      v1.0.0 -> v1.1.0\n",
				"  locked  a.example/gone    removed v1.0.0\n",
				"  locked  a.example/new     added v0.1.0\n",
				"  locked  a.example/rehash  v1.0.0 (integrity changed)\n",
			},
			[]string{"lockfile changed without a manifest change"}},
		{"go.sum alone", map[string]string{"go.sum": goSumBase}, map[string]string{"go.sum": goSumHead},
			[]string{
				"  go.sum  dependency file, modified: 1 added, 1 removed, 2 changed, 1 go.mod line\n",
				"  go.sum  lockfile changed without a manifest change\n",
			}, nil, nil},
		{"package-lock.json: integrity, registry and git source", map[string]string{"package.json": "{}", "package-lock.json": npmLockBase}, map[string]string{"package.json": `{"name":"x"}`, "package-lock.json": npmLockHead},
			[]string{
				"  package-lock.json  dependency file, modified: 2 added, 1 changed\n",
				"  package-lock.json  a  locked, integrity changed, same version: 1.0.0\n",
				"  package-lock.json  b  locked, alt-registry source added: 2.0.0 (npm.corp.example)\n",
				"  package-lock.json  c  locked, git source added: 1.0.0 (git+https://github.com/o/c.git#abc)\n",
			},
			[]string{"  locked  b  added 2.0.0 (alt-registry source: npm.corp.example)\n"},
			[]string{"lockfile changed without a manifest change"}},
		{"pnpm-lock.yaml of a workspace with a manifest below it", map[string]string{"pnpm-lock.yaml": "lockfileVersion: '9.0'\n\npackages:\n\n  a@1.0.0:\n    resolution: {integrity: sha512-A}\n", "web/package.json": "{}"},
			map[string]string{"pnpm-lock.yaml": "lockfileVersion: '9.0'\n\npackages:\n\n  a@1.1.0:\n    resolution: {integrity: sha512-A}\n", "web/package.json": `{"name":"w"}`},
			[]string{"  pnpm-lock.yaml  dependency file, modified: 1 changed\n"}, nil, []string{"lockfile changed without a manifest change"}},
		{"yarn.lock alone", map[string]string{"yarn.lock": "# yarn lockfile v1\n\n\na@^1:\n  version \"1.0.0\"\n"}, map[string]string{"yarn.lock": "# yarn lockfile v1\n\n\na@^1:\n  version \"1.0.1\"\n"},
			[]string{
				"  yarn.lock  dependency file, modified: 1 changed\n",
				"  yarn.lock  lockfile changed without a manifest change\n",
			}, nil, nil},
		{"Cargo.lock below the manifest that changed", map[string]string{"Cargo.toml": "[package]\nname = \"a\"\n", "crates/a/Cargo.lock": "version = 3\n"},
			map[string]string{"Cargo.toml": "[package]\nname = \"b\"\n", "crates/a/Cargo.lock": "version = 4\n"},
			[]string{
				"  crates/a/Cargo.lock  dependency file, modified: no dependency changes\n",
				"  crates/a/Cargo.lock  lockfile changed without a manifest change\n",
			}, nil, nil},
		{"poetry.lock with a pyproject.toml of another directory", map[string]string{"poetry.lock": "[[package]]\nname = \"a\"\nversion = \"1\"\n", "sub/pyproject.toml": "[project]\n"},
			map[string]string{"poetry.lock": "[[package]]\nname = \"a\"\nversion = \"2\"\n", "sub/pyproject.toml": "[project]\nname = \"s\"\n"},
			[]string{
				"  poetry.lock  dependency file, modified: 1 changed\n",
				"  poetry.lock  lockfile changed without a manifest change\n",
			}, nil, nil},
		{"bun.lock is path-only", map[string]string{"bun.lock": "{}"}, map[string]string{"bun.lock": "{\"a\":1}"},
			[]string{
				"  bun.lock  dependency file, modified\n",
				"  bun.lock  lockfile changed without a manifest change\n",
			}, nil, nil},
		{"lockfile that does not parse", map[string]string{"package-lock.json": npmLockBase}, map[string]string{"package-lock.json": `{"lockfileVersion":3,`},
			[]string{"  package-lock.json  dependency file, modified: not parsed: invalid or unsupported format\n"}, nil, nil},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			r := rangeOf(t, tc.base, tc.head)
			got := squash(r.run(t, "summary", "main..feature").stdout)
			for _, want := range tc.lines {
				if !strings.Contains(got, squash(want)) {
					t.Errorf("summary lacks %q:\n%s", want, got)
				}
			}
			all := squash(r.run(t, "summary", "--all", "main..feature").stdout)
			for _, want := range tc.all {
				if !strings.Contains(all, squash(want)) {
					t.Errorf("--all lacks %q:\n%s", want, all)
				}
			}
			for _, unwanted := range tc.absent {
				if strings.Contains(got, squash(unwanted)) {
					t.Errorf("summary has %q:\n%s", unwanted, got)
				}
			}
		})
	}
}

func TestLockfileOverTheSizeBoundIsNotParsed(t *testing.T) {
	big := strings.Repeat("a.example/m v1.0.0 h1:"+strings.Repeat("x", 40)+"=\n", (32<<20)/64+1)
	r := rangeOf(t, map[string]string{"go.sum": goSumBase}, map[string]string{"go.sum": big})
	want := "  go.sum  dependency file, modified: not parsed: over 32 MiB\n"
	if got := r.run(t, "summary", "main..feature").stdout; !strings.Contains(got, want) {
		t.Errorf("range lacks %q:\n%s", want, got)
	}
	r.git("checkout", "-q", "main")
	r.write("go.sum", big)
	if got := r.run(t, "summary", "--uncommitted").stdout; !strings.Contains(got, want) {
		t.Errorf("working tree lacks %q:\n%s", want, got)
	}
}

func TestLockfilesAfterTheFirstTenAreNotParsed(t *testing.T) {
	base, head := map[string]string{}, map[string]string{}
	for i := range 11 {
		base[fmt.Sprintf("m%02d/go.sum", i)] = "a v1 h1:a=\n"
		head[fmt.Sprintf("m%02d/go.sum", i)] = "a v2 h1:b=\n"
	}
	got := rangeOf(t, base, head).run(t, "summary", "--all", "main..feature").stdout
	if n := strings.Count(got, "dependency file, modified: 1 changed\n"); n != 10 {
		t.Errorf("%d lockfiles parsed, want 10:\n%s", n, got)
	}
	if !strings.Contains(got, "  m10/go.sum  dependency file, modified: not parsed: after the first 10 lockfiles\n") {
		t.Errorf("no reason for the eleventh:\n%s", got)
	}
}

func TestModeChangeOfALockfileIsNotALockfileOnlyChange(t *testing.T) {
	r := newRepo(t, "main")
	r.write("go.sum", goSumBase)
	r.commit("c1")
	r.makeExecutable("go.sum")
	got := r.run(t, "summary", "--uncommitted").stdout
	if strings.Contains(got, "lockfile changed without a manifest change") {
		t.Errorf("a mode change is a lockfile-only change:\n%s", got)
	}
}

func TestLargeLockfileStaysCompactInTheBrief(t *testing.T) {
	var base, head strings.Builder
	base.WriteString(`{"lockfileVersion":3,"packages":{"":{}`)
	head.WriteString(`{"lockfileVersion":3,"packages":{"":{}`)
	for i := range 1000 {
		fmt.Fprintf(&base, `,"node_modules/p%04d":{"version":"1.0.0","integrity":"sha512-a%d"}`, i, i)
		if i < 20 {
			fmt.Fprintf(&head, `,"node_modules/p%04d":{"version":"1.0.0","integrity":"sha512-b%d"}`, i, i)
		} else {
			fmt.Fprintf(&head, `,"node_modules/p%04d":{"version":"1.1.0","resolved":"https://npm.corp.example/p/-/p-1.tgz","integrity":"sha512-b%d"}`, i, i)
		}
	}
	base.WriteString("}}")
	head.WriteString("}}")
	r := rangeOf(t, map[string]string{"package-lock.json": base.String()}, map[string]string{"package-lock.json": head.String()})
	got := columns(r.run(t, "summary", "main..feature").stdout)
	if want := "  package-lock.json  dependency file, modified: 1000 changed, 995 notable not listed\n"; !strings.Contains(got, want) {
		t.Errorf("brief lacks %q:\n%s", want, got)
	}
	if n := strings.Count(got, "integrity changed, same version"); n != 5 {
		t.Errorf("%d integrity facts listed, want the 5 that come first:\n%s", n, got)
	}
	if n := strings.Count(got, "\n"); n > 18 {
		t.Errorf("brief has %d lines for 1000 changes:\n%s", n, got)
	}
	all := r.run(t, "summary", "--all", "main..feature").stdout
	if n := strings.Count(all, "  locked  p"); n != 500 {
		t.Errorf("--all lists %d lines, want 500", n)
	}
	if !strings.Contains(all, "  +500 more, see --json\n") {
		t.Errorf("--all lacks the count of the rest:\n%s", all)
	}
}

func TestLockfileJSON(t *testing.T) {
	r := rangeOf(t, map[string]string{"package-lock.json": npmLockBase}, map[string]string{"package-lock.json": npmLockHead})
	var doc struct {
		Results struct {
			Sensitive []struct {
				Lockfile     bool
				LockfileOnly bool
				Dependencies []map[string]any
			}
		}
	}
	if err := json.Unmarshal([]byte(r.run(t, "summary", "--json", "main..feature").stdout), &doc); err != nil {
		t.Fatal(err)
	}
	s := doc.Results.Sensitive
	if len(s) != 1 || !s[0].Lockfile || !s[0].LockfileOnly || len(s[0].Dependencies) != 3 {
		t.Fatalf("sensitive = %+v", s)
	}
	for i, want := range []string{`"integrityChanged":true`, `"origin":"npm.corp.example"`, `"origin":"git+https://github.com/o/c.git#abc"`} {
		b, _ := json.Marshal(s[0].Dependencies[i])
		if !strings.Contains(strings.ReplaceAll(string(b), ",", ",\n"), want) && !strings.Contains(string(b), want) {
			t.Errorf("dependency %d lacks %s: %s", i, want, b)
		}
	}
	over := rangeOf(t, map[string]string{"package-lock.json": npmLockBase}, map[string]string{"package-lock.json": "{"})
	if got := over.run(t, "summary", "--json", "main..feature").stdout; !strings.Contains(got, `"dependenciesNotParsed":true`) || !strings.Contains(got, `"notParsedReason":"invalid or unsupported format"`) {
		t.Errorf("JSON of a lockfile that does not parse:\n%s", got)
	}
}

func TestPatchOnStdinHasOnlyThePathFactOfALockfile(t *testing.T) {
	r := rangeOf(t, map[string]string{"go.sum": goSumBase}, map[string]string{"go.sum": goSumHead})
	patch := r.git("diff", "main", "feature") + "\n"
	text := run(t, patch, "summary", "--all").stdout
	if !strings.Contains(text, "  go.sum  dependency file, modified\n") || strings.Contains(text, "dependencies:") || strings.Contains(text, "lockfile changed") {
		t.Errorf("patch summary has lockfile facts:\n%s", text)
	}
	var doc struct {
		Results struct {
			Sensitive []map[string]any
		}
	}
	if err := json.Unmarshal([]byte(run(t, patch, "summary", "--json").stdout), &doc); err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"dependencies", "dependenciesNotParsed", "lockfile", "lockfileOnly", "notParsedReason"} {
		if _, ok := doc.Results.Sensitive[0][field]; ok {
			t.Errorf("patch JSON has %s", field)
		}
	}
}
