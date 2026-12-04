package manifest_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/scoutbin/review/internal/manifest"
)

// diff renders the changes of a manifest as "scope name change from -> to [source]", a moved scope as "from>to".
func diff(t *testing.T, path, base, head string) []string {
	t.Helper()
	var b, h []byte
	if base != "-" {
		b = []byte(base)
	}
	if head != "-" {
		h = []byte(head)
	}
	deps, ok := manifest.Diff(path, b, h)
	if !ok {
		return []string{"not parsed"}
	}
	var out []string
	for _, d := range deps {
		scope := d.Scope
		if d.Change == "moved" {
			scope = d.FromScope + ">" + d.Scope
		}
		line := fmt.Sprintf("%s %s %s", scope, d.Name, d.Change)
		switch d.Change {
		case "added":
			line += " " + d.To
		case "removed":
			line += " " + d.From
		default:
			line += " " + d.From + " -> " + d.To
		}
		if d.Source != "" {
			line += " [" + d.Source + "]"
		}
		out = append(out, line)
	}
	return out
}

type testcase struct {
	name       string
	base, head string
	want       []string
}

func run(t *testing.T, path string, testcases []testcase) {
	t.Helper()
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			if got := diff(t, path, tc.base, tc.head); !slices.Equal(got, tc.want) {
				t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(tc.want, "\n"))
			}
		})
	}
}

func TestGoMod(t *testing.T) {
	run(t, "go.mod", []testcase{
		{"no change", "module a\n\ngo 1.22\n", "module b\n\ngo 1.22\n", nil},
		{"added, removed and changed", `module a

go 1.22

require (
	example.com/keep v1.0.0
	example.com/gone v1.0.0
	example.com/up v1.0.0
)
`, `module a

go 1.22

require (
	example.com/keep v1.0.0
	example.com/new v0.1.0
	example.com/up v1.2.0
)
`, []string{
			"require example.com/gone removed v1.0.0",
			"require example.com/new added v0.1.0",
			"require example.com/up changed v1.0.0 -> v1.2.0",
		}},
		{"indirect is its own scope", "module a\n\nrequire example.com/x v1.0.0 // indirect\nrequire example.com/y v1.0.0\n",
			"module a\n\nrequire example.com/x v1.0.0\nrequire example.com/y v1.0.0 // indirect\n", []string{
				"require>indirect example.com/y moved v1.0.0 -> v1.0.0",
				"indirect>require example.com/x moved v1.0.0 -> v1.0.0",
			}},
		{"a move with a new version", "module a\n\nrequire example.com/x v1.0.0\n",
			"module a\n\nrequire example.com/x v1.1.0 // indirect\n", []string{"require>indirect example.com/x moved v1.0.0 -> v1.1.0"}},
		{"single line directives and quotes", "module a\nrequire \"example.com/q\" v1.0.0\n", "module a\nrequire `example.com/q` v1.1.0\n",
			[]string{"require example.com/q changed v1.0.0 -> v1.1.0"}},
		{"go and toolchain", "module a\n\ngo 1.22\ntoolchain go1.22.1\n", "module a\n\ngo 1.23\ntoolchain go1.23.4\n", []string{
			"go go changed 1.22 -> 1.23",
			"toolchain toolchain changed go1.22.1 -> go1.23.4",
		}},
		{"replace to a path and to a module", "module a\n\nreplace example.com/a => ../a\n", `module a

replace (
	example.com/a => ../b
	example.com/c v1.0.0 => example.com/d v1.1.0
)
`, []string{
			"replace example.com/a changed ../a -> ../b [path]",
			"replace example.com/c v1.0.0 added example.com/d v1.1.0",
		}},
		{"exclude added and removed", "module a\n\nexclude example.com/x v1.0.0\n", "module a\n\nexclude example.com/x v1.0.1\n", []string{
			"exclude example.com/x v1.0.0 removed ",
			"exclude example.com/x v1.0.1 added ",
		}},
		{"new file", "-", "module a\n\nrequire example.com/x v1.0.0\n", []string{"require example.com/x added v1.0.0"}},
		{"deleted file", "module a\n\nrequire example.com/x v1.0.0\n", "-", []string{"require example.com/x removed v1.0.0"}},
		{"comments and malformed lines are ignored", "module a\n// require example.com/x v1.0.0\nrequire example.com/y\n", "module a\n", nil},
	})
}

func TestPackageJSON(t *testing.T) {
	run(t, "package.json", []testcase{
		{"groups", `{"dependencies":{"a":"^1.0.0","b":"1.0.0"},"devDependencies":{"c":"1.0.0"}}`,
			`{"dependencies":{"a":"^1.1.0","d":"2.0.0"},"devDependencies":{},"peerDependencies":{"e":">=1"},"optionalDependencies":{"f":"1"}}`, []string{
				"dependencies a changed ^1.0.0 -> ^1.1.0",
				"dependencies b removed 1.0.0",
				"dependencies d added 2.0.0",
				"devDependencies c removed 1.0.0",
				"optionalDependencies f added 1",
				"peerDependencies e added >=1",
			}},
		{"moving between groups", `{"dependencies":{"a":"1"}}`, `{"devDependencies":{"a":"2"}}`, []string{
			"dependencies>devDependencies a moved 1 -> 2",
		}},
		{"overrides are not a group of dependencies", `{"dependencies":{"a":"1"}}`, `{"overrides":{"a":"1"}}`, []string{
			"dependencies a removed 1",
			"overrides a added 1",
		}},
		{"non-registry specs", `{"dependencies":{"a":"1.0.0"}}`, `{"dependencies":{"a":"github:x/a#abc","b":"git+https://u:secret@host/b.git","c":"https://h/c.tgz","d":"file:../d","e":"npm:other@1","f":"x/y","g":"workspace:*","h":"link:../h"}}`, []string{
			"dependencies a changed 1.0.0 -> github:x/a#abc [git]",
			"dependencies b added git+https://***@host/b.git [git]",
			"dependencies c added https://h/c.tgz [url]",
			"dependencies d added file:../d [path]",
			"dependencies e added npm:other@1 [alias]",
			"dependencies f added x/y [git]",
			"dependencies g added workspace:* [workspace]",
			"dependencies h added link:../h [path]",
		}},
		{"bundled dependencies", `{"bundleDependencies":["a"]}`, `{"bundledDependencies":["b"]}`, []string{
			"bundleDependencies a removed ",
			"bundleDependencies b added ",
		}},
		{"install scripts only", `{"scripts":{"test":"go","postinstall":"a","prepare":"p"}}`, `{"scripts":{"test":"jest","postinstall":"b","preinstall":"c","build":"x"}}`, []string{
			"script postinstall changed a -> b",
			"script preinstall added c",
			"script prepare removed p",
		}},
		{"overrides, resolutions and pnpm", `{"overrides":{"a":"1"}}`, `{"overrides":{"a":{".":"2","b":"3"},"c":"4"},"resolutions":{"d":"5"},"pnpm":{"overrides":{"e":"6"}}}`, []string{
			"overrides a changed 1 -> 2",
			"overrides a > b added 3",
			"overrides c added 4",
			"pnpm.overrides e added 6",
			"resolutions d added 5",
		}},
		{"a spec that is not a string is kept as JSON", `{"dependencies":{"a":"1"}}`, `{"dependencies":{"a":{"v":1}}}`, []string{`dependencies a changed 1 -> {"v":1}`}},
		{"invalid JSON", `{"dependencies":{"a":"1"}}`, `{"dependencies":`, []string{"not parsed"}},
		{"not an object", `{}`, `[]`, []string{"not parsed"}},
		{"empty file", `{}`, ``, []string{"not parsed"}},
		{"nothing relevant changed", `{"name":"a","version":"1"}`, `{"name":"a","version":"2"}`, nil},
	})
}

func TestCargoToml(t *testing.T) {
	run(t, "Cargo.toml", []testcase{
		{"sections", `[package]
name = "x"

[dependencies]
serde = "1.0"
gone = "0.1"

[dev-dependencies]
tempfile = { version = "3.0", features = ["a"] }

[build-dependencies]
cc = "1.0"
`, `[package]
name = "x"

[dependencies]
serde = { version = "1.1", features = ["derive"] }
fresh = "2"

[dev-dependencies]
tempfile = { version = "3.1" }

[build-dependencies]
cc = "1.0"
`, []string{
			"dependencies fresh added 2",
			"dependencies gone removed 0.1",
			"dependencies serde changed 1.0 -> 1.1",
			"dev-dependencies tempfile changed 3.0 -> 3.1",
		}},
		{"moving between dependency tables", "[dependencies]\nserde = \"1\"\n", "[build-dependencies]\nserde = \"1.1\"\n", []string{
			"dependencies>build-dependencies serde moved 1 -> 1.1",
		}},
		{"git, path and registry sources", `[dependencies]
a = "1"
`, `[dependencies]
a = { git = "https://user:pw@github.com/x/a", rev = "abc" }
b = { path = "../b" }
c = { version = "1", registry = "internal" }
d.workspace = true
e = { package = "real", version = "1" }
`, []string{
			"dependencies a changed 1 -> https://***@github.com/x/a#abc [git]",
			"dependencies b added ../b [path]",
			"dependencies c added 1 registry internal [alt-registry]",
			"dependencies d added workspace [workspace]",
			"dependencies real added 1",
		}},
		{"dependency as its own table", "[dependencies.a]\nversion = \"1\"\n", "[dependencies.a]\nversion = \"2\"\ngit = \"https://h/a\"\n", []string{
			"dependencies a changed 1 -> 2 https://h/a [git]",
		}},
		{"target, workspace, patch and replace", `[target.'cfg(unix)'.dependencies]
libc = "0.2"
`, `[target.'cfg(unix)'.dependencies]
libc = "0.3"

[workspace.dependencies]
w = "1"

[patch.crates-io]
a = { path = "../a" }

[patch."https://github.com/x/y"]
b = { git = "https://github.com/z/b" }

[replace]
"c:1.0.0" = { git = "https://github.com/z/c" }
`, []string{
			"patch.crates-io a added ../a [path]",
			"patch.https://github.com/x/y b added https://github.com/z/b [git]",
			"replace c:1.0.0 added https://github.com/z/c [git]",
			"target.cfg(unix).dependencies libc changed 0.2 -> 0.3",
			"workspace.dependencies w added 1",
		}},
		{"toml syntax of a manifest", "# c\n[dependencies]\n\n a = [\n \"x\", # c\n]\ndesc = \"\"\"\nline\\\n   two\\u0041\"\"\"\nb = 'lit' # note\nn = { version = \"1\" , features = [ \"a\", \"b\", ], opt = true }\n", "[dependencies]\n", []string{
			"dependencies a removed ",
			"dependencies b removed lit",
			"dependencies desc removed linetwoA",
			"dependencies n removed 1",
		}},
		{"invalid toml", "[dependencies]\na = \"1\"\n", "[dependencies\na = \"1\"\n", []string{"not parsed"}},
		{"unclosed string", "[dependencies]\na = \"1\n", "[dependencies]\n", []string{"not parsed"}},
		{"value without key", "a = \"1\"\n", "= 1\n", []string{"not parsed"}},
		{"text after a value", "[dependencies]\na = \"1\" b\n", "[dependencies]\n", []string{"not parsed"}},
		{"nesting that is too deep", "a = " + strings.Repeat("[", 100) + strings.Repeat("]", 100) + "\n", "[dependencies]\n", []string{"not parsed"}},
		{"bad escape", "[dependencies]\na = \"\\q\"\n", "[dependencies]\n", []string{"not parsed"}},
		{"not UTF-8", "[dependencies]\na = \"\xff\"\n", "[dependencies]\n", []string{"not parsed"}},
	})
}

func TestLongLine(t *testing.T) {
	long := "a" + strings.Repeat(".a", 1<<19)
	got := diff(t, "requirements.txt", long+"==1\n", long+"==2\n")
	if len(got) != 1 || !strings.Contains(got[0], " changed ") || len(got[0]) > 1<<11 {
		t.Errorf("a line over the bound should be one clipped entry compared in full, got %d lines: %.200s", len(got), strings.Join(got, "\n"))
	}
}

func TestRequirements(t *testing.T) {
	run(t, "requirements-dev.txt", []testcase{
		{"names are normalised and specifiers compared", "Django_Rest.Framework==1.0\nrequests>=2\n# comment\nflask\n", "django-rest-framework==1.1\nrequests>=2  # pinned\nnumpy[extra]>=1; python_version<'3.9'\n", []string{
			"requirements django-rest-framework changed ==1.0 -> ==1.1",
			"requirements flask removed ",
			"requirements numpy added [extra]>=1; python_version<'3.9'",
		}},
		{"same package with two markers", "a==1; python_version<'3'\na==2; python_version>='3'\n", "a==1; python_version<'3'\na==3; python_version>='3'\n", []string{
			"requirements a changed ==2; python_version>='3' -> ==3; python_version>='3'",
		}},
		{"url, vcs and path requirements", "a==1\n", `a @ https://user:pw@host/a.whl
git+https://github.com/x/b.git@v1#egg=B_pkg
./local/c
-e git+ssh://git@github.com/x/d.git#egg=d
--editable ../e
`, []string{
			"editable ../e added ../e [path]",
			"editable d added git+ssh://git@github.com/x/d.git#egg=d [git]",
			"requirements ./local/c added ./local/c [path]",
			"requirements a changed ==1 -> @ https://***@host/a.whl [url]",
			"requirements b-pkg added git+https://github.com/x/b.git@v1#egg=B_pkg [git]",
		}},
		{"index options and includes", "-r base.txt\n", `--index-url https://u:p@mirror/simple
--extra-index-url=https://extra/simple
-c constraints.txt
--pre
`, []string{
			"include base.txt removed ",
			"include constraints.txt added ",
			"index --extra-index-url added https://extra/simple [url]",
			"index --index-url added https://***@mirror/simple [url]",
			"option --pre added ",
		}},
		{"hashes and continuations", "a==1 \\\n    --hash=sha256:aa\n", "a==1 \\\n    --hash=sha256:bb \\\n    --hash=sha256:cc\n", nil},
	})
}

func TestPyproject(t *testing.T) {
	run(t, "pyproject.toml", []testcase{
		{"project dependencies and extras", `[project]
name = "x"
dependencies = ["Requests>=2", "old"]

[project.optional-dependencies]
dev = ["pytest==7"]
`, `[project]
name = "x"
dependencies = [
  "requests>=2.1",
  "pkg @ git+https://github.com/x/pkg",
]

[project.optional-dependencies]
dev = ["pytest==8"]
docs = ["sphinx"]

[dependency-groups]
lint = ["ruff", {include-group = "dev"}]

[build-system]
requires = ["setuptools>=61"]
`, []string{
			"build-system.requires setuptools added >=61",
			"dependencies old removed ",
			"dependencies pkg added @ git+https://github.com/x/pkg [git]",
			"dependencies requests changed >=2 -> >=2.1",
			"dependency-groups.lint ruff added ",
			"optional-dependencies.dev pytest changed ==7 -> ==8",
			"optional-dependencies.docs sphinx added ",
		}},
		{"moving into an extra", "[project]\ndependencies = [\"a>=1\"]\n", "[project.optional-dependencies]\ndev = [\"a>=1\"]\n", []string{
			"dependencies>optional-dependencies.dev a moved >=1 -> >=1",
		}},
		{"poetry and uv", `[tool.poetry.dependencies]
python = "^3.10"
Flask = "^2.0"
`, `[tool.poetry.dependencies]
python = "^3.11"
Flask = { version = "^3.0", extras = ["async"] }
mylib = { git = "https://github.com/x/mylib", branch = "main" }

[tool.poetry.group.test.dependencies]
pytest = "^8"

[tool.uv.sources]
other = { path = "../other" }
`, []string{
			"poetry.dependencies flask changed ^2.0 -> ^3.0",
			"poetry.dependencies mylib added https://github.com/x/mylib#main [git]",
			"poetry.dependencies python changed ^3.10 -> ^3.11",
			"poetry.group.test pytest added ^8",
			"tool.uv.sources other added ../other [path]",
		}},
		{"invalid toml", "[project]\n", "[project\n", []string{"not parsed"}},
	})
}

func TestUnsupportedAndBounds(t *testing.T) {
	if manifest.Supported("pom.xml") || !manifest.Supported("sub/Requirements-test.TXT") {
		t.Error("Supported does not follow the manifests that are read")
	}
	if _, ok := manifest.Diff("pom.xml", []byte("<a/>"), []byte("<b/>")); ok {
		t.Error("an unsupported manifest was parsed")
	}
	var many strings.Builder
	for i := range 2001 {
		fmt.Fprintf(&many, "p%d==1\n", i)
	}
	if _, ok := manifest.Diff("requirements.txt", nil, []byte(many.String())); ok {
		t.Error("a manifest over the entry limit was parsed")
	}
	if _, ok := manifest.Diff("requirements.txt", []byte("a==1\n"), []byte(many.String()[:len(many.String())/2])); !ok {
		t.Error("a manifest within the limit was not parsed")
	}
}
