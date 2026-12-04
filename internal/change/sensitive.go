package change

import (
	"path"
	"strings"

	"github.com/scoutbin/review/internal/patch"
)

// Kind says what makes a file worth a look whatever its content.
type Kind string

// Kinds of sensitive file. The first four come from the path of a file, the
// last three from its mode.
const (
	Dependency Kind = "dependency"
	CI         Kind = "ci"
	Build      Kind = "build"
	Governance Kind = "governance"
	Mode       Kind = "mode"
	Symlink    Kind = "symlink"
	Submodule  Kind = "submodule"
)

// Kinds lists the kinds in the order a file reports them.
var Kinds = []Kind{Dependency, CI, Build, Governance, Mode, Symlink, Submodule}

// SensitiveFile is a file that matched at least one kind, whether it is shown
// or skipped. Path is the new path, or the old path of a deleted file. OldOID
// and NewOID name the two sides, for reading a manifest. Manifest says whether
// the dependency changes of a manifest or lockfile were read, and Dependencies
// holds them. Workflow holds the findings of a workflow or action file that was
// read, and WorkflowState says whether it was. Reason says why a lockfile or a
// workflow was not parsed. Lockfile is set for a file that is a lockfile
// whatever its format, and LockfileOnly when no manifest of its ecosystem
// changed beside it.
type SensitiveFile struct {
	Path         string
	OldPath      string
	Status       patch.Status
	Kinds        []Kind
	OldMode      string
	NewMode      string
	OldOID       string
	NewOID       string
	Manifest     ManifestState
	Reason       string
	Dependencies []DependencyChange
	Lockfile     bool
	LockfileOnly bool

	Workflow      []WorkflowFinding
	WorkflowState ManifestState
}

type pathRule struct {
	kind  Kind
	names []string
	paths []string
}

// pathRules is the one table of sensitive paths. Matching is case-insensitive,
// so patterns are lowercase. A name without a slash matches the base name at
// any depth, and one with a slash the end of a path. A path matches from the
// repository root: a glob where * stops at a slash, or a directory and
// everything under it when it ends in a slash.
var pathRules = []pathRule{
	{Dependency, []string{
		"go.mod", "go.sum", "go.work.sum", "package.json", "package-lock.json", "npm-shrinkwrap.json",
		"pnpm-lock.yaml", "yarn.lock", "bun.lock", "bun.lockb", "requirements*.txt", "pyproject.toml",
		"poetry.lock", "uv.lock", "pdm.lock", "pipfile", "pipfile.lock", "cargo.toml", "cargo.lock",
		"gemfile", "gemfile.lock", "pom.xml", "build.gradle", "build.gradle.kts", "gradle.lockfile",
		"*.csproj", "packages.lock.json", "directory.packages.props", "composer.json", "composer.lock",
	}, nil},
	{CI, []string{
		"action.yml", "action.yaml", ".gitlab-ci.yml", "azure-pipelines.yml", "jenkinsfile",
	}, []string{".github/workflows/", ".github/actions/", ".circleci/", ".buildkite/"}},
	{Build, []string{
		"makefile", "gnumakefile", "dockerfile*", "*.dockerfile", "docker-compose*.yml", "docker-compose*.yaml",
		"build.rs", ".npmrc", ".yarnrc", ".yarnrc.yml", ".pypirc", "pip.conf", ".cargo/config",
		".cargo/config.toml", "nuget.config", "go.work",
	}, []string{".goreleaser.yml", ".goreleaser.yaml", "install.sh", "install.ps1", "setup.py"}},
	{Governance, []string{
		".gitattributes", ".gitmodules", "agents.md", "claude.md",
	}, []string{
		"codeowners", ".github/codeowners", "docs/codeowners", ".github/dependabot.yml", ".github/dependabot.yaml",
		"renovate.json", "renovate.json5", ".github/renovate.json", ".github/renovate.json5",
		"security.md", ".github/security.md", "docs/security.md", ".github/copilot-instructions.md",
		".claude/", ".cursor/rules/", "license*",
	}},
}

func (r pathRule) matches(p string) bool {
	base := path.Base(p)
	for _, n := range r.names {
		if strings.Contains(n, "/") {
			if p == n || strings.HasSuffix(p, "/"+n) {
				return true
			}
		} else if ok, _ := path.Match(n, base); ok {
			return true
		}
	}
	for _, g := range r.paths {
		if strings.HasSuffix(g, "/") {
			if strings.HasPrefix(p, g) {
				return true
			}
		} else if ok, _ := path.Match(g, p); ok {
			return true
		}
	}
	return false
}

// sensitive reports the kinds of a file from its paths, new and old, and its
// modes, in the order of Kinds.
func sensitive(f patch.File) (SensitiveFile, bool) {
	var kinds []Kind
	for _, r := range pathRules {
		for _, p := range []string{f.Path, f.OldPath} {
			if p != "" && r.matches(strings.ToLower(p)) {
				kinds = append(kinds, r.kind)
				break
			}
		}
	}
	if modeChanged(f) {
		kinds = append(kinds, Mode)
	}
	if f.OldMode == patch.LinkMode || f.NewMode == patch.LinkMode {
		kinds = append(kinds, Symlink)
	}
	if f.OldMode == patch.GitlinkMode || f.NewMode == patch.GitlinkMode {
		kinds = append(kinds, Submodule)
	}
	if len(kinds) == 0 {
		return SensitiveFile{}, false
	}
	return SensitiveFile{Path: f.Path, OldPath: f.OldPath, Status: f.Status, Kinds: kinds, OldMode: f.OldMode,
		NewMode: f.NewMode, OldOID: f.OldOID, NewOID: f.NewOID}, true
}

// modeChanged is whether a file became executable, new or old, or went
// between two regular modes. A link or a gitlink has a kind of its own.
func modeChanged(f patch.File) bool {
	special := func(m string) bool { return m == patch.LinkMode || m == patch.GitlinkMode }
	switch {
	case special(f.OldMode), special(f.NewMode):
		return false
	case f.OldMode == "":
		return f.NewMode == patch.ExecMode
	}
	return f.NewMode != "" && f.NewMode != f.OldMode
}
