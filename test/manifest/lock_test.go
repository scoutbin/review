package manifest_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/scoutbin/review/internal/change"
	"github.com/scoutbin/review/internal/manifest"
)

// lockDiff renders the changes of a lockfile as "scope name change from -> to", then "[source origin]" and "!integrity" where they are set.
func lockDiff(t *testing.T, path, base, head string) []string {
	t.Helper()
	var b, h []byte
	if base != "-" {
		b = []byte(base)
	}
	if head != "-" {
		h = []byte(head)
	}
	deps, err := manifest.DiffLock(path, b, h)
	if err != nil {
		return []string{"error: " + err.Error()}
	}
	var out []string
	for _, d := range deps {
		line := fmt.Sprintf("%s %s %s", d.Scope, d.Name, d.Change)
		switch d.Change {
		case "added":
			line += " " + d.To
		case "removed":
			line += " " + d.From
		default:
			line += " " + d.From + " -> " + d.To
		}
		if d.Source != "" {
			line += " [" + d.Source + " " + d.Origin + "]"
		}
		if d.Integrity {
			line += " !integrity"
		}
		out = append(out, line)
	}
	return out
}

func runLock(t *testing.T, path string, testcases []testcase) {
	t.Helper()
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			if got := lockDiff(t, path, tc.base, tc.head); !slices.Equal(got, tc.want) {
				t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(tc.want, "\n"))
			}
		})
	}
}

func TestGoSum(t *testing.T) {
	runLock(t, "go.sum", []testcase{
		{"added, removed, changed, integrity and go.mod hashes", `a.example/m v1.0.0 h1:AAA=
a.example/m v1.0.0/go.mod h1:BBB=
b.example/gone v1.0.0 h1:C=
c.example/up v1.0.0 h1:D=
d.example/same v1.0.0 h1:E=
e.example/rehash v1.0.0 h1:F=
`, `a.example/m v1.0.0 h1:AAA=
a.example/m v1.0.0/go.mod h1:BBB2=
c.example/up v1.1.0 h1:D2=
d.example/same v1.0.0 h1:E=
e.example/rehash v1.0.0 h1:F2=
f.example/new v0.1.0 h1:G=
`, []string{
			"go.mod a.example/m changed v1.0.0 -> v1.0.0 !integrity",
			"locked b.example/gone removed v1.0.0",
			"locked c.example/up changed v1.0.0 -> v1.1.0",
			"locked e.example/rehash changed v1.0.0 -> v1.0.0 !integrity",
			"locked f.example/new added v0.1.0",
		}},
		{"two versions of a module pair by version", "m v1.0.0 h1:a=\nm v1.1.0 h1:b=\n", "m v1.1.0 h1:b2=\nm v1.2.0 h1:c=\n", []string{
			"locked m changed v1.0.0 -> v1.2.0",
			"locked m changed v1.1.0 -> v1.1.0 !integrity",
		}},
		{"a reordered file has no changes", "a v1 h1:a=\nb v1 h1:b=\n", "b v1 h1:b=\na v1 h1:a=\n", nil},
		{"a new file", "-", "a v1 h1:a=\n", []string{"locked a added v1"}},
		{"a deleted file", "a v1 h1:a=\n", "-", []string{"locked a removed v1"}},
		{"a line of two fields", "a v1\n", "a v1 h1:a=\n", []string{"error: invalid or unsupported format"}},
		{"a merge conflict", "a v1 h1:a=\n", "<<<<<<< HEAD\na v1 h1:a=\n", []string{"error: invalid or unsupported format"}},
	})
}

const npmV3Base = `{"name":"x","lockfileVersion":3,"packages":{
"":{"name":"x","dependencies":{"a":"^1"}},
"node_modules/a":{"version":"1.0.0","resolved":"https://registry.npmjs.org/a/-/a-1.0.0.tgz","integrity":"sha512-A","dependencies":{"deep":"1"}},
"node_modules/x/node_modules/a":{"version":"1.0.0","resolved":"https://registry.npmjs.org/a/-/a-1.0.0.tgz","integrity":"sha512-A"},
"node_modules/gone":{"version":"1.0.0","integrity":"sha512-G"},
"node_modules/up":{"version":"1.0.0","integrity":"sha512-U"},
"node_modules/rehash":{"version":"1.0.0","resolved":"https://registry.npmjs.org/rehash/-/rehash-1.0.0.tgz","integrity":"sha512-R1"},
"node_modules/moved":{"version":"1.0.0","resolved":"https://registry.npmjs.org/moved/-/moved-1.0.0.tgz","integrity":"sha512-M"}
}}`

const npmV3Head = `{"name":"x","lockfileVersion":3,"packages":{
"":{"name":"x"},
"node_modules/a":{"version":"1.0.0","resolved":"https://registry.npmjs.org/a/-/a-1.0.0.tgz","integrity":"sha512-A"},
"node_modules/x/node_modules/a":{"version":"1.0.0","resolved":"https://registry.npmjs.org/a/-/a-1.0.0.tgz","integrity":"sha512-A"},
"node_modules/up":{"version":"1.1.0","integrity":"sha512-U2"},
"node_modules/rehash":{"version":"1.0.0","resolved":"https://registry.npmjs.org/rehash/-/rehash-1.0.0.tgz","integrity":"sha512-R2"},
"node_modules/moved":{"version":"1.0.0","resolved":"https://mirror.example.com/moved/-/moved-1.0.0.tgz","integrity":"sha512-M"},
"node_modules/@s/corp":{"version":"2.0.0","resolved":"https://user:secret@npm.corp.example/@s/corp/-/corp-2.0.0.tgz?token=t","integrity":"sha512-C"},
"node_modules/tarball":{"version":"1.0.0","resolved":"https://example.com/tarball.tgz","integrity":"sha512-T"},
"node_modules/git":{"version":"1.0.0","resolved":"git+ssh://git@github.com/o/git.git#abc"},
"node_modules/alias":{"name":"real","version":"1.0.0","resolved":"https://registry.npmjs.org/real/-/real-1.0.0.tgz"},
"node_modules/w":{"resolved":"packages/w","link":true},
"node_modules/outside":{"resolved":"../outside","link":true},
"packages/w":{"name":"w","version":"1.0.0"}
}}`

func TestPackageLock(t *testing.T) {
	runLock(t, "package-lock.json", []testcase{
		{"version 3: every kind of change", npmV3Base, npmV3Head, []string{
			"locked @s/corp added 2.0.0 [alt-registry npm.corp.example]",
			"locked git added 1.0.0 [git git+ssh://github.com/o/git.git#abc]",
			"locked gone removed 1.0.0",
			"locked moved changed 1.0.0 -> 1.0.0 [alt-registry mirror.example.com]",
			"locked outside added  [path ../outside]",
			"locked real added 1.0.0",
			"locked rehash changed 1.0.0 -> 1.0.0 !integrity",
			"locked tarball added 1.0.0 [url https://example.com/tarball.tgz]",
			"locked up changed 1.0.0 -> 1.1.0",
			"locked w added  [workspace ]",
			"locked w added 1.0.0 [workspace ]",
		}},
		{"version 1: nested dependencies", `{"lockfileVersion":1,"dependencies":{
"a":{"version":"1.0.0","resolved":"https://registry.npmjs.org/a/-/a-1.0.0.tgz","integrity":"sha512-A","dependencies":{"n":{"version":"1.0.0","integrity":"sha512-N"}}},
"b":{"version":"1.0.0"}}}`, `{"lockfileVersion":1,"dependencies":{
"a":{"version":"1.0.0","resolved":"https://registry.npmjs.org/a/-/a-1.0.0.tgz","integrity":"sha512-A","dependencies":{"n":{"version":"1.0.1","integrity":"sha512-N2"}}},
"g":{"version":"github:o/g#abc"}}}`, []string{
			"locked b removed 1.0.0",
			"locked g added github:o/g#abc [git github:o/g#abc]",
			"locked n changed 1.0.0 -> 1.0.1",
		}},
		{"version 2 reads packages and not the repeated dependencies", `{"lockfileVersion":2,"packages":{"":{},"node_modules/a":{"version":"1.0.0"}},"dependencies":{"ghost":{"version":"9.9.9"}}}`,
			`{"lockfileVersion":2,"packages":{"":{},"node_modules/a":{"version":"1.1.0"}},"dependencies":{"ghost":{"version":"9.9.9"}}}`,
			[]string{"locked a changed 1.0.0 -> 1.1.0"}},
		{"an empty lockfile", `{"lockfileVersion":3}`, `{"lockfileVersion":3,"packages":{"":{}}}`, nil},
		{"not JSON", `{"lockfileVersion":3}`, "not json", []string{"error: invalid or unsupported format"}},
		{"not an object", `{"lockfileVersion":3}`, `[]`, []string{"error: invalid or unsupported format"}},
		{"no lockfile version", `{"lockfileVersion":3}`, `{"packages":{}}`, []string{"error: invalid or unsupported format"}},
		{"text after the document", `{"lockfileVersion":3}`, `{"lockfileVersion":3} {}`, []string{"error: invalid or unsupported format"}},
		{"a version that is not a string", `{"lockfileVersion":3}`, `{"lockfileVersion":3,"packages":{"node_modules/a":{"version":5}}}`, []string{"error: invalid or unsupported format"}},
		{"a tree nested past the bound", `{"lockfileVersion":3}`,
			`{"lockfileVersion":1,"dependencies":` + strings.Repeat(`{"a":{"version":"1","dependencies":`, 70) + `{}` + strings.Repeat("}}", 70) + `}`,
			[]string{"error: invalid or unsupported format"}},
	})
}

const pnpmV9Base = `lockfileVersion: '9.0'

settings:
  autoInstallPeers: true

importers:

  .:
    dependencies:
      a:
        specifier: ^1.0.0
        version: 1.0.0

packages:

  a@1.0.0:
    resolution: {integrity: sha512-A}

  '@s/gone@1.0.0':
    resolution: {integrity: sha512-G}

  up@1.0.0:
    resolution: {integrity: sha512-U}

  rehash@1.0.0:
    resolution: {integrity: sha512-R1}
    engines: {node: '>=8'}

snapshots:

  a@1.0.0: {}
  ghost@1.0.0: {}
`

const pnpmV9Head = `lockfileVersion: '9.0'

packages:

  a@1.0.0:
    resolution: {integrity: sha512-A}

  up@1.1.0:
    resolution: {integrity: sha512-U2}

  rehash@1.0.0:
    resolution: {integrity: sha512-R2}

  corp@2.0.0:
    resolution: {integrity: sha512-C, tarball: https://user:secret@npm.corp.example/corp/-/corp-2.0.0.tgz}

  tarball@https://codeload.github.com/o/t/tar.gz/abc:
    resolution: {tarball: https://codeload.github.com/o/t/tar.gz/abc}

  'gitdep@git+https://github.com/o/gitdep.git#abc':
    resolution: {commit: abc, repo: https://github.com/o/gitdep.git, type: git}

  loc@file:../loc:
    resolution: {directory: ../loc, type: directory}

snapshots:

  a@1.0.0: {}
`

func TestPnpmLock(t *testing.T) {
	runLock(t, "pnpm-lock.yaml", []testcase{
		{"a flow resolution that a formatter moved to the next lines", "lockfileVersion: 9.0\n\npackages:\n\n  \"a@1.0.0\":\n    resolution: {integrity: sha512-A}\n\n  \"b@1.0.0\":\n    resolution: {integrity: sha512-B}\n",
			"lockfileVersion: 9.0\n\npackages:\n\n  \"a@1.0.0\":\n    resolution:\n      { integrity: sha512-A }\n\n  \"b@1.0.0\":\n    resolution:\n      {\n        integrity: sha512-B2,\n        tarball: https://npm.corp.example/b/-/b-1.0.0.tgz,\n      }\n",
			[]string{"locked b changed 1.0.0 -> 1.0.0 [alt-registry npm.corp.example] !integrity"}},
		{"version 9: every kind of change", pnpmV9Base, pnpmV9Head, []string{
			"locked @s/gone removed 1.0.0",
			"locked corp added 2.0.0 [alt-registry npm.corp.example]",
			"locked gitdep added git+https://github.com/o/gitdep.git#abc [git https://github.com/o/gitdep.git#abc]",
			"locked loc added file:../loc [path ../loc]",
			"locked rehash changed 1.0.0 -> 1.0.0 !integrity",
			"locked tarball added https://codeload.github.com/o/t/tar.gz/abc [url https://codeload.github.com/o/t/tar.gz/abc]",
			"locked up changed 1.0.0 -> 1.1.0",
		}},
		{"version 6: peers and a block resolution", `lockfileVersion: '6.0'

packages:

  /react-dom@18.2.0(react@18.2.0):
    resolution:
      integrity: sha512-R1
    peerDependencies:
      react: ^18.2.0
    dev: false

  /@s/x@1.0.0:
    resolution: {integrity: sha512-X}
`, `lockfileVersion: '6.0'

packages:

  /react-dom@18.3.0(react@18.3.0):
    resolution:
      integrity: sha512-R2
    dev: false

  /@s/x@1.0.0:
    resolution: {integrity: sha512-X}
`, []string{"locked react-dom changed 18.2.0 -> 18.3.0"}},
		{"version 5: the version is the last segment", `lockfileVersion: 5.4

packages:

  /lodash/4.17.20:
    resolution: {integrity: sha512-L1}
    dev: false

  /@s/x/1.0.0_react@18.0.0:
    resolution: {integrity: sha512-X}
`, `lockfileVersion: 5.4

packages:

  /lodash/4.17.21:
    resolution: {integrity: sha512-L2}
    dev: false

  /@s/x/1.0.0_react@18.0.0:
    resolution: {integrity: sha512-X}
`, []string{"locked lodash changed 4.17.20 -> 4.17.21"}},
		{"CRLF line ends", "lockfileVersion: '9.0'\r\n\r\npackages:\r\n\r\n  a@1.0.0:\r\n    resolution: {integrity: sha512-A}\r\n", "lockfileVersion: '9.0'\r\n\r\npackages:\r\n\r\n  a@1.1.0:\r\n    resolution: {integrity: sha512-A}\r\n",
			[]string{"locked a changed 1.0.0 -> 1.1.0"}},
		{"a file without packages", "lockfileVersion: '9.0'\n\nimporters:\n  .: {}\n", "lockfileVersion: '9.0'\n\npackages: {}\n", nil},
		{"no lockfile version", "lockfileVersion: '9.0'\n", "packages:\n  a@1.0.0:\n", []string{"error: invalid or unsupported format"}},
		{"a package key without a colon", "lockfileVersion: '9.0'\n", "lockfileVersion: '9.0'\npackages:\n  a@1.0.0\n", []string{"error: invalid or unsupported format"}},
	})
}

func TestYarnLock(t *testing.T) {
	runLock(t, "yarn.lock", []testcase{
		{"classic: every kind of change", `# yarn lockfile v1


"@s/gone@^1.0.0":
  version "1.0.0"
  resolved "https://registry.yarnpkg.com/@s/gone/-/gone-1.0.0.tgz#abc"
  integrity sha512-G

a@^1.0.0, a@^1.1.0:
  version "1.1.0"
  resolved "https://registry.yarnpkg.com/a/-/a-1.1.0.tgz#abc"
  integrity sha512-A
  dependencies:
    n "^1.0.0"

up@^1.0.0:
  version "1.0.0"
  resolved "https://registry.yarnpkg.com/up/-/up-1.0.0.tgz#abc"
  integrity sha512-U

rehash@^1.0.0:
  version "1.0.0"
  resolved "https://registry.yarnpkg.com/rehash/-/rehash-1.0.0.tgz#abc"
  integrity sha512-R1
`, `# yarn lockfile v1


a@^1.0.0, a@^1.1.0:
  version "1.1.0"
  resolved "https://registry.yarnpkg.com/a/-/a-1.1.0.tgz#abc"
  integrity sha512-A

up@^1.0.0:
  version "1.1.0"
  resolved "https://registry.npmjs.org/up/-/up-1.1.0.tgz#abc"
  integrity sha512-U2

rehash@^1.0.0:
  version "1.0.0"
  resolved "https://registry.yarnpkg.com/rehash/-/rehash-1.0.0.tgz#abc"
  integrity sha512-R2

corp@^2.0.0:
  version "2.0.0"
  resolved "https://npm.corp.example/corp/-/corp-2.0.0.tgz#abc"
  integrity sha512-C

"gitdep@git+https://github.com/o/gitdep.git#abc":
  version "1.0.0"
  resolved "git+https://github.com/o/gitdep.git#abc"
`, []string{
			"locked @s/gone removed 1.0.0",
			"locked corp added 2.0.0 [alt-registry npm.corp.example]",
			"locked gitdep added 1.0.0 [git git+https://github.com/o/gitdep.git#abc]",
			"locked rehash changed 1.0.0 -> 1.0.0 !integrity",
			"locked up changed 1.0.0 -> 1.1.0",
		}},
		{"berry: every kind of change", `# This file is generated by running "yarn install" inside your project.

__metadata:
  version: 8
  cacheKey: 10

"a@npm:^1.0.0":
  version: 1.0.0
  resolution: "a@npm:1.0.0"
  checksum: A1
  languageName: node
  linkType: hard

"rehash@npm:^1.0.0":
  version: 1.0.0
  resolution: "rehash@npm:1.0.0"
  checksum: R1
  languageName: node
  linkType: hard

"app@workspace:.":
  version: 0.0.0-use.local
  resolution: "app@workspace:."
  languageName: unknown
  linkType: soft
`, `__metadata:
  version: 8
  cacheKey: 10

"a@npm:^1.0.0":
  version: 1.1.0
  resolution: "a@npm:1.1.0"
  checksum: A2
  languageName: node
  linkType: hard

"rehash@npm:^1.0.0":
  version: 1.0.0
  resolution: "rehash@npm:1.0.0"
  checksum: R2
  languageName: node
  linkType: hard

"app@workspace:.":
  version: 0.0.1-use.local
  resolution: "app@workspace:."
  languageName: unknown
  linkType: soft

"loc@file:../loc::locator=app%40workspace%3A.":
  version: 1.0.0
  resolution: "loc@file:../loc::locator=app%40workspace%3A."
  languageName: node
  linkType: hard

"t@patch:t@npm%3A5.0.0#~builtin<compat/t>":
  version: 5.0.0
  resolution: "t@patch:t@npm%3A5.0.0#~builtin<compat/t>::version=5.0.0&hash=abc"
  checksum: P
  languageName: node
  linkType: hard
`, []string{
			"locked a changed 1.0.0 -> 1.1.0",
			"locked app changed 0.0.0-use.local -> 0.0.1-use.local [workspace ]",
			"locked loc added 1.0.0 [path file:../loc::locator=app%40workspace%3A.]",
			"locked rehash changed 1.0.0 -> 1.0.0 !integrity",
			"locked t added 5.0.0",
		}},
		{"an empty file", "# yarn lockfile v1\n", "", nil},
		{"text that is not an entry", "# yarn lockfile v1\n", "this is not a lockfile\n", []string{"error: invalid or unsupported format"}},
		{"a merge conflict", "# yarn lockfile v1\n", "<<<<<<< HEAD\na@^1:\n  version \"1\"\n=======\n", []string{"error: invalid or unsupported format"}},
		{"a field before any header", "# yarn lockfile v1\n", "  version \"1\"\n", []string{"error: invalid or unsupported format"}},
	})
}

func TestCargoLock(t *testing.T) {
	const crates = "registry+https://github.com/rust-lang/crates.io-index"
	runLock(t, "Cargo.lock", []testcase{
		{"every kind of change", `version = 3

[[package]]
name = "app"
version = "0.1.0"

[[package]]
name = "gone"
version = "1.0.0"
source = "` + crates + `"
checksum = "g"

[[package]]
name = "up"
version = "1.0.0"
source = "` + crates + `"
checksum = "u1"

[[package]]
name = "rehash"
version = "1.0.0"
source = "` + crates + `"
checksum = "r1"

[[package]]
name = "sparse"
version = "1.0.0"
source = "sparse+https://index.crates.io/"
checksum = "s"
`, `version = 3

[[package]]
name = "app"
version = "0.2.0"

[[package]]
name = "up"
version = "1.1.0"
source = "` + crates + `"
checksum = "u2"

[[package]]
name = "rehash"
version = "1.0.0"
source = "` + crates + `"
checksum = "r2"

[[package]]
name = "sparse"
version = "1.0.0"
source = "sparse+https://index.crates.io/"
checksum = "s"

[[package]]
name = "corp"
version = "2.0.0"
source = "registry+https://crates.corp.example/index"
checksum = "c"

[[package]]
name = "fromgit"
version = "0.3.0"
source = "git+https://user:secret@github.com/o/fromgit?rev=abc#0123456789"
`, []string{
			"locked app changed 0.1.0 -> 0.2.0 [workspace ]",
			"locked corp added 2.0.0 [alt-registry crates.corp.example]",
			"locked fromgit added 0.3.0 [git https://github.com/o/fromgit#0123456789]",
			"locked gone removed 1.0.0",
			"locked rehash changed 1.0.0 -> 1.0.0 !integrity",
			"locked up changed 1.0.0 -> 1.1.0",
		}},
		{"a document that is not TOML", "version = 3\n", "[[package\n", []string{"error: invalid or unsupported format"}},
		{"no packages", "version = 3\n", "version = 4\n", nil},
	})
}

func TestPythonLocks(t *testing.T) {
	poetryBase := `[[package]]
name = "Requests_Lib"
version = "2.0.0"
description = "x"

[[package]]
name = "gone"
version = "1.0.0"
`
	poetryHead := `[[package]]
name = "requests-lib"
version = "2.1.0"

[[package]]
name = "fromgit"
version = "1.0.0"

[package.source]
type = "git"
url = "https://github.com/o/fromgit.git"
reference = "main"
resolved_reference = "abc"

[[package]]
name = "corp"
version = "1.0.0"

[package.source]
type = "legacy"
url = "https://pypi.corp.example/simple"
reference = "corp"

[[package]]
name = "pypi"
version = "1.0.0"

[package.source]
type = "legacy"
url = "https://pypi.org/simple"

[[package]]
name = "local"
version = "1.0.0"

[package.source]
type = "directory"
url = "../local"
`
	uvBase := `version = 1
requires-python = ">=3.12"

[[package]]
name = "app"
version = "0.1.0"
source = { editable = "." }

[[package]]
name = "requests"
version = "2.0.0"
source = { registry = "https://pypi.org/simple" }
sdist = { url = "https://files.pythonhosted.org/r.tar.gz", hash = "sha256:a" }
`
	uvHead := `version = 1
requires-python = ">=3.12"

[[package]]
name = "app"
version = "0.2.0"
source = { editable = "." }

[[package]]
name = "requests"
version = "2.1.0"
source = { registry = "https://pypi.org/simple" }

[[package]]
name = "corp"
version = "1.0.0"
source = { registry = "https://pypi.corp.example/simple" }

[[package]]
name = "fromgit"
version = "1.0.0"
source = { git = "https://github.com/o/fromgit.git?rev=main#abc" }

[[package]]
name = "fromurl"
version = "1.0.0"
source = { url = "https://example.com/f.whl" }

[[package]]
name = "local"
version = "1.0.0"
source = { directory = "../local" }
`
	runLock(t, "poetry.lock", []testcase{
		{"poetry: every kind of change", poetryBase, poetryHead, []string{
			"locked corp added 1.0.0 [alt-registry pypi.corp.example]",
			"locked fromgit added 1.0.0 [git https://github.com/o/fromgit.git#abc]",
			"locked gone removed 1.0.0",
			"locked local added 1.0.0 [path ../local]",
			"locked pypi added 1.0.0",
			"locked requests-lib changed 2.0.0 -> 2.1.0",
		}},
	})
	runLock(t, "uv.lock", []testcase{
		{"uv: every kind of change", uvBase, uvHead, []string{
			"locked app changed 0.1.0 -> 0.2.0 [workspace ]",
			"locked corp added 1.0.0 [alt-registry pypi.corp.example]",
			"locked fromgit added 1.0.0 [git https://github.com/o/fromgit.git#abc]",
			"locked fromurl added 1.0.0 [url https://example.com/f.whl]",
			"locked local added 1.0.0 [path ../local]",
			"locked requests changed 2.0.0 -> 2.1.0",
		}},
	})
}

func TestLockfilesOverTheEntryBound(t *testing.T) {
	n := change.MaxLockEntries + 1
	repeat := func(format string) string {
		var b strings.Builder
		for i := range n {
			fmt.Fprintf(&b, format, i, i)
		}
		return b.String()
	}
	testcases := []struct {
		path, head string
	}{
		{"go.sum", repeat("m%d v1.0.0 h1:%d=\n")},
		{"package-lock.json", `{"lockfileVersion":3,"packages":{` + strings.TrimSuffix(repeat(`"node_modules/p%d":{"version":"%d"},`), ",") + `}}`},
		{"yarn.lock", repeat("p%d@^1:\n  version \"%d\"\n\n")},
		{"pnpm-lock.yaml", "lockfileVersion: '9.0'\n\npackages:\n\n" + repeat("  p%d@%d.0.0:\n    resolution: {integrity: sha512-x}\n\n")},
		{"Cargo.lock", repeat("[[package]]\nname = \"p%d\"\nversion = \"%d\"\n")},
		{"uv.lock", repeat("[[package]]\nname = \"p%d\"\nversion = \"%d\"\n")},
	}
	for _, tc := range testcases {
		t.Run(tc.path, func(t *testing.T) {
			_, err := manifest.DiffLock(tc.path, nil, []byte(tc.head))
			if !errors.Is(err, manifest.ErrTooMany) {
				t.Errorf("error = %v, want %v", err, manifest.ErrTooMany)
			}
		})
	}
}

func TestLockOf(t *testing.T) {
	testcases := []struct {
		path     string
		ok       bool
		manifest string
		parsed   bool
	}{
		{"go.sum", true, "go.mod", true},
		{"web/PNPM-LOCK.YAML", true, "package.json", true},
		{"bun.lock", true, "package.json", false},
		{"Pipfile.lock", true, "pipfile", false},
		{"go.mod", false, "", false},
		{"lock.txt", false, "", false},
	}
	for _, tc := range testcases {
		t.Run(tc.path, func(t *testing.T) {
			lock, ok := manifest.LockOf(tc.path)
			if ok != tc.ok || lock.Manifest != tc.manifest || (lock.MaxSize > 0) != tc.parsed {
				t.Errorf("LockOf = %+v, %v", lock, ok)
			}
		})
	}
}
