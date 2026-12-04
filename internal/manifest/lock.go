package manifest

import (
	"cmp"
	"errors"
	"fmt"
	"net/url"
	"path"
	"slices"
	"strings"

	"github.com/scoutbin/review/internal/change"
	"github.com/scoutbin/review/internal/text"
)

// Scopes of a locked package. go.sum holds a second hash for each module
// version, of its go.mod file, which has a scope of its own.
const (
	lockScope  = "locked"
	goModScope = "go.mod"
)

// Errors of a lockfile. Anything else a parser reports is ErrInvalid.
var (
	ErrInvalid = errors.New("invalid or unsupported format")
	ErrTooMany = fmt.Errorf("over %d packages", change.MaxLockEntries)
)

// tomlLockSize bounds the lockfiles read by the TOML parser, which keeps a
// whole document in memory.
const tomlLockSize = 8 << 20

// Lock describes a lockfile. Manifest is the base name of the manifest that
// declares what the lockfile resolves, and Nested is set when that manifest may
// stand below the lockfile, as in a workspace. MaxSize is the largest side that
// is read, and zero for a lockfile that is not parsed.
type Lock struct {
	Manifest string
	Nested   bool
	MaxSize  int64
}

var lockfiles = []struct {
	name  string
	lock  Lock
	parse parser
}{
	{"go.sum", Lock{"go.mod", false, change.MaxLockSize}, goSum},
	{"go.work.sum", Lock{"go.work", false, change.MaxLockSize}, goSum},
	{"package-lock.json", Lock{"package.json", true, change.MaxLockSize}, packageLock},
	{"npm-shrinkwrap.json", Lock{"package.json", true, change.MaxLockSize}, packageLock},
	{"pnpm-lock.yaml", Lock{"package.json", true, change.MaxLockSize}, pnpmLock},
	{"yarn.lock", Lock{"package.json", true, change.MaxLockSize}, yarnLock},
	{"bun.lock", Lock{Manifest: "package.json", Nested: true}, nil},
	{"bun.lockb", Lock{Manifest: "package.json", Nested: true}, nil},
	{"cargo.lock", Lock{"cargo.toml", true, tomlLockSize}, cargoLock},
	{"poetry.lock", Lock{"pyproject.toml", false, tomlLockSize}, pythonLock},
	{"uv.lock", Lock{"pyproject.toml", true, tomlLockSize}, pythonLock},
	{"pdm.lock", Lock{Manifest: "pyproject.toml", Nested: true}, nil},
	{"pipfile.lock", Lock{Manifest: "pipfile"}, nil},
	{"gemfile.lock", Lock{Manifest: "gemfile"}, nil},
	{"composer.lock", Lock{Manifest: "composer.json"}, nil},
}

// LockOf returns the lockfile at p, by base name, and whether it is one.
func LockOf(p string) (Lock, bool) {
	base := strings.ToLower(path.Base(p))
	for _, l := range lockfiles {
		if l.name == base {
			return l.lock, true
		}
	}
	return Lock{}, false
}

// Lengths of the text of a locked package that are kept, so that a hostile
// lockfile cannot fill a brief.
const (
	maxLockName   = 214
	maxLockSpec   = 128
	maxLockOrigin = 256
)

// DiffLock returns the package changes of the lockfile at p, sorted by scope
// and name. A nil side is a file that does not exist. The error is ErrTooMany
// when a side holds more than change.MaxLockEntries packages and ErrInvalid
// when a side does not parse or p is not a parsed lockfile.
func DiffLock(p string, base, head []byte) ([]change.DependencyChange, error) {
	parse := lockParser(p)
	if parse == nil {
		return nil, ErrInvalid
	}
	var sides [2][]entry
	for i, data := range [][]byte{base, head} {
		if data == nil {
			continue
		}
		es, err := parse(data)
		switch {
		case errors.Is(err, ErrTooMany), err == nil && len(es) > change.MaxLockEntries:
			return nil, ErrTooMany
		case err != nil:
			return nil, ErrInvalid
		}
		for j := range es {
			e := &es[j]
			e.name = text.Clip(redact(e.name), maxLockName)
			e.spec = text.Clip(redact(e.spec), maxLockSpec)
			e.origin = text.Clip(redact(e.origin), maxLockOrigin)
			e.hash = text.Clip(e.hash, maxLockOrigin)
		}
		sides[i] = es
	}
	return diffLock(sides[0], sides[1]), nil
}

func lockParser(p string) parser {
	base := strings.ToLower(path.Base(p))
	for _, l := range lockfiles {
		if l.name == base {
			return l.parse
		}
	}
	return nil
}

// diffLock pairs the packages of a name in linear time. Equal entries cancel.
// Of the rest, those of one version pair first, which is how a checksum or a
// source that changed under the same version shows, then the others pair in
// order of version as changes.
func diffLock(base, head []entry) []change.DependencyChange {
	left := make(map[entry]int, len(base))
	for _, e := range base {
		left[e]++
	}
	var added, removed []entry
	for _, e := range head {
		if left[e] > 0 {
			left[e]--
		} else {
			added = append(added, e)
		}
	}
	for _, e := range base {
		if left[e] > 0 {
			left[e]--
			removed = append(removed, e)
		}
	}
	type key struct{ scope, name string }
	groups := map[key]*[2][]entry{}
	for side, es := range [][]entry{removed, added} {
		for _, e := range es {
			k := key{e.scope, e.name}
			if groups[k] == nil {
				groups[k] = &[2][]entry{}
			}
			groups[k][side] = append(groups[k][side], e)
		}
	}
	var out []change.DependencyChange
	for k, g := range groups {
		out = append(out, pairVersions(k.scope, k.name, g[0], g[1])...)
	}
	sortChanges(out)
	return out
}

func pairVersions(scope, name string, old, now []entry) []change.DependencyChange {
	byVersion := func(a, b entry) int {
		return cmp.Or(cmp.Compare(a.spec, b.spec), cmp.Compare(a.hash, b.hash), cmp.Compare(a.origin, b.origin))
	}
	slices.SortFunc(old, byVersion)
	slices.SortFunc(now, byVersion)
	var out []change.DependencyChange
	var rest [2][]entry
	i, j := 0, 0
	for i < len(old) && j < len(now) {
		switch c := cmp.Compare(old[i].spec, now[j].spec); {
		case c == 0:
			out = append(out, lockChange(scope, name, &old[i], &now[j]))
			i++
			j++
		case c < 0:
			rest[0] = append(rest[0], old[i])
			i++
		default:
			rest[1] = append(rest[1], now[j])
			j++
		}
	}
	rest[0], rest[1] = append(rest[0], old[i:]...), append(rest[1], now[j:]...)
	for k := range max(len(rest[0]), len(rest[1])) {
		var o, n *entry
		if k < len(rest[0]) {
			o = &rest[0][k]
		}
		if k < len(rest[1]) {
			n = &rest[1][k]
		}
		out = append(out, lockChange(scope, name, o, n))
	}
	return out
}

// lockChange is the change from old to now, either of which is nil for a
// package that was added or removed. A checksum counts as changed only when
// both sides have one under one version.
func lockChange(scope, name string, old, now *entry) change.DependencyChange {
	d := change.DependencyChange{Name: name, Scope: scope}
	switch {
	case now == nil:
		d.Change, d.From, d.Source, d.Origin = change.DependencyRemoved, old.spec, old.source, old.origin
	case old == nil:
		d.Change, d.To, d.Source, d.Origin = change.DependencyAdded, now.spec, now.source, now.origin
	default:
		d.Change, d.From, d.To, d.Source, d.Origin = change.DependencyChanged, old.spec, now.spec, now.source, now.origin
		d.Integrity = old.spec == now.spec && old.hash != "" && now.hash != "" && old.hash != now.hash
	}
	return d
}

// goSum reads the module versions of go.sum. The hash of a go.mod file is a
// separate entry in its own scope.
func goSum(data []byte) ([]entry, error) {
	var out []entry
	for line := range strings.Lines(string(data)) {
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		if len(f) != 3 {
			return nil, ErrInvalid
		}
		e := entry{scope: lockScope, name: f[0], spec: f[1], hash: f[2]}
		if v, ok := strings.CutSuffix(f[1], "/go.mod"); ok {
			e.scope, e.spec = goModScope, v
		}
		if out = append(out, e); len(out) > change.MaxLockEntries {
			return nil, ErrTooMany
		}
	}
	return out, nil
}

// npmHosts are the default registries of npm and yarn.
var npmHosts = map[string]bool{"registry.npmjs.org": true, "registry.yarnpkg.com": true}

// npmSource tells where the resolved URL of an npm, yarn or pnpm package
// points: empty for the default registry. A URL on another host with the
// "/-/" tarball path of a registry is an alternative registry and any other
// one a tarball. A registry is named by its host, the rest by their URL.
func npmSource(resolved string) (source, origin string) {
	r := strings.TrimSpace(resolved)
	lower := strings.ToLower(r)
	switch {
	case r == "":
		return "", ""
	case hasPrefix(lower, "git+", "git://", "git@", "ssh://", "github:", "gitlab:", "bitbucket:", "gist:"):
		return change.SourceGit, cleanURL(r)
	case hasPrefix(lower, "file:", "link:"):
		return change.SourcePath, r
	case hasPrefix(lower, "http://", "https://"):
		u, err := url.Parse(r)
		if err != nil {
			return change.SourceURL, cleanURL(r)
		}
		host := strings.ToLower(u.Host)
		switch {
		case npmHosts[host]:
			return "", ""
		case strings.Contains(u.Path, "/-/"):
			return change.SourceAltRegistry, host
		}
	}
	return change.SourceURL, cleanURL(r)
}

func hasPrefix(s string, prefixes ...string) bool {
	return slices.ContainsFunc(prefixes, func(p string) bool { return strings.HasPrefix(s, p) })
}

// cleanURL drops the user and the query of a URL, which can hold a token. A
// text that is not a URL is only redacted.
func cleanURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return redact(raw)
	}
	u.User, u.RawQuery = nil, ""
	return u.String()
}

// hostOf is the host of a registry URL, or the text when it has none.
func hostOf(raw string) string {
	if u, err := url.Parse(raw); err == nil && u.Host != "" {
		return strings.ToLower(u.Host)
	}
	return redact(raw)
}
