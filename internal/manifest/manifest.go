// Package manifest reads the dependencies a manifest declares and reports what
// changed between two versions of it. It reads text only and never runs a
// package manager.
package manifest

import (
	"cmp"
	"errors"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/scoutbin/review/internal/change"
)

// entry is one declaration of a manifest.
type entry struct {
	scope  string
	name   string
	spec   string
	source string
	// origin and hash are read from lockfiles: where a non-registry source
	// points and the checksum of the package.
	origin string
	hash   string
}

type parser func([]byte) ([]entry, error)

var errTooMany = errors.New("manifest has too many entries")

// Supported lists the manifests that are read, by base name.
var parsers = []struct {
	glob  string
	parse parser
}{
	{"go.mod", goMod},
	{"package.json", packageJSON},
	{"cargo.toml", cargoToml},
	{"pyproject.toml", pyproject},
	{"requirements*.txt", requirements},
}

func parserOf(p string) (parser, bool) {
	base := strings.ToLower(path.Base(p))
	for _, m := range parsers {
		if ok, _ := path.Match(m.glob, base); ok {
			return m.parse, true
		}
	}
	return nil, false
}

// Supported is whether the dependencies of the file at p are read.
func Supported(p string) bool {
	_, ok := parserOf(p)
	return ok
}

// Diff returns the dependency changes of the manifest at p, sorted by scope,
// name and change. A nil side is a file that does not exist. It is false when
// a side does not parse or holds more than change.MaxEntries entries.
func Diff(p string, base, head []byte) ([]change.DependencyChange, bool) {
	parse, ok := parserOf(p)
	if !ok {
		return nil, false
	}
	var sides [2][]entry
	for i, data := range [][]byte{base, head} {
		if data == nil {
			continue
		}
		es, err := parse(data)
		if err != nil || len(es) > change.MaxEntries {
			return nil, false
		}
		for j := range es {
			es[j].name, es[j].spec = redact(es[j].name), redact(es[j].spec)
		}
		sides[i] = es
	}
	return diff(sides[0], sides[1]), true
}

// diff pairs the entries of a scope and name. Equal entries cancel, and the
// rest pair in order as changes, so two lines for one package that differ by
// a marker still compare.
func diff(base, head []entry) []change.DependencyChange {
	type key struct{ scope, name string }
	group := func(es []entry) map[key][]entry {
		m := map[key][]entry{}
		for _, e := range es {
			m[key{e.scope, e.name}] = append(m[key{e.scope, e.name}], e)
		}
		return m
	}
	b, h := group(base), group(head)
	keys := map[key]bool{}
	for k := range b {
		keys[k] = true
	}
	for k := range h {
		keys[k] = true
	}
	var out []change.DependencyChange
	for k := range keys {
		old, now := b[k], h[k]
		for i := 0; i < len(old); i++ {
			if j := slices.Index(now, old[i]); j >= 0 {
				old, now = slices.Delete(slices.Clone(old), i, i+1), slices.Delete(slices.Clone(now), j, j+1)
				i--
			}
		}
		for i := 0; i < max(len(old), len(now)); i++ {
			d := change.DependencyChange{Name: k.name, Scope: k.scope}
			switch {
			case i >= len(now):
				d.Change, d.From, d.Source = change.DependencyRemoved, old[i].spec, old[i].source
			case i >= len(old):
				d.Change, d.To, d.Source = change.DependencyAdded, now[i].spec, now[i].source
			default:
				d.Change, d.From, d.To, d.Source = change.DependencyChanged, old[i].spec, now[i].spec, now[i].source
			}
			out = append(out, d)
		}
	}
	out = pairMoves(out)
	sortChanges(out)
	return out
}

func sortChanges(out []change.DependencyChange) {
	slices.SortFunc(out, func(a, b change.DependencyChange) int {
		return cmp.Or(cmp.Compare(a.Scope, b.Scope), cmp.Compare(a.Name, b.Name), cmp.Compare(a.Change, b.Change),
			cmp.Compare(a.FromScope, b.FromScope), cmp.Compare(a.From, b.From), cmp.Compare(a.To, b.To),
			cmp.Compare(a.Origin, b.Origin))
	})
}

// scopeGroup names the scopes among which an entry can move: where a module
// or package stands in the same manifest without being added or removed.
func scopeGroup(scope string) string {
	switch {
	case scope == "require", scope == "indirect":
		return "go"
	case slices.Contains([]string{"dependencies", "devDependencies", "peerDependencies", "optionalDependencies", "dev-dependencies", "build-dependencies"}, scope),
		strings.HasPrefix(scope, "optional-dependencies."), strings.HasPrefix(scope, "dependency-groups."):
		return "dependencies"
	case scope == "poetry.dependencies", scope == "poetry.dev-dependencies", strings.HasPrefix(scope, "poetry.group."):
		return "poetry"
	}
	return ""
}

// pairMoves turns a removal and an addition of one name in scopes of the same
// group into one move.
func pairMoves(in []change.DependencyChange) []change.DependencyChange {
	var out []change.DependencyChange
	used := make([]bool, len(in))
	for i, r := range in {
		if r.Change != change.DependencyRemoved || scopeGroup(r.Scope) == "" {
			continue
		}
		for j, a := range in {
			if used[j] || a.Change != change.DependencyAdded || a.Name != r.Name || scopeGroup(a.Scope) != scopeGroup(r.Scope) {
				continue
			}
			used[i], used[j] = true, true
			out = append(out, change.DependencyChange{Name: r.Name, Change: change.DependencyMoved, From: r.From, To: a.To,
				Scope: a.Scope, Source: a.Source, FromScope: r.Scope})
			break
		}
	}
	for i, d := range in {
		if !used[i] {
			out = append(out, d)
		}
	}
	return out
}

var credentials = regexp.MustCompile(`(?i)([a-z][a-z0-9+.-]*://)([^/@\s]*)@`)

// redact hides the user and password of a URL, which a manifest must not
// leak into a brief. The user git of a clone URL is not a secret.
func redact(s string) string {
	if !strings.Contains(s, "://") {
		return s
	}
	return credentials.ReplaceAllStringFunc(s, func(m string) string {
		parts := credentials.FindStringSubmatch(m)
		if parts[2] == "git" {
			return m
		}
		return parts[1] + "***@"
	})
}

var gitShorthand = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+(#.*)?$`)

// specSource tells where a version spec of npm, pip or cargo points: empty for
// a registry.
func specSource(spec string) string {
	s := strings.ToLower(strings.TrimSpace(spec))
	for _, c := range []struct {
		prefixes []string
		source   string
	}{
		{[]string{"git+", "git://", "git@", "ssh://", "github:", "gitlab:", "bitbucket:", "gist:"}, change.SourceGit},
		{[]string{"http://", "https://"}, change.SourceURL},
		{[]string{"file:", "link:", "portal:", "./", "../", "/", "~/"}, change.SourcePath},
		{[]string{"npm:"}, change.SourceAlias},
		{[]string{"workspace:"}, change.SourceWorkspace},
	} {
		if slices.ContainsFunc(c.prefixes, func(p string) bool { return strings.HasPrefix(s, p) }) {
			return c.source
		}
	}
	if gitShorthand.MatchString(strings.TrimSpace(spec)) {
		return change.SourceGit
	}
	return ""
}
