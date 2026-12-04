package change

import "strings"

// Bounds of what review reads of dependency manifests. A manifest with more
// entries on a side than MaxEntries, and every manifest after the first
// MaxManifests of a change, is not parsed.
const (
	MaxEntries   = 2000
	MaxManifests = 50
)

// ManifestState says whether the dependency changes of a sensitive file were
// read. It is empty for a file that is not a supported manifest and for a
// change without sources.
type ManifestState string

// States of a manifest.
const (
	ManifestParsed    ManifestState = "parsed"
	ManifestNotParsed ManifestState = "not parsed"
)

// Changes of a dependency.
const (
	DependencyAdded   = "added"
	DependencyRemoved = "removed"
	DependencyChanged = "changed"
	DependencyMoved   = "moved"
)

// Sources of a dependency that is not read from the default registry.
const (
	SourceGit         = "git"
	SourceURL         = "url"
	SourcePath        = "path"
	SourceAlias       = "alias"
	SourceAltRegistry = "alt-registry"
	SourceWorkspace   = "workspace"
)

// DependencyChange is one change inside a manifest. Scope says where the entry
// stands, such as dependencies, indirect, replace or script. From and To are
// the version or spec before and after, empty on the side that has none.
// Source is empty for a registry. A moved entry keeps its name and stands in a
// scope of the same group on each side: Scope is where it is now, FromScope
// where it was, and From and To hold its version on both sides.
type DependencyChange struct {
	Name      string
	Change    string
	From      string
	To        string
	Scope     string
	Source    string
	FromScope string
}

// notableScopes hold entries that change what is installed or run, whatever
// their source.
var notableScopes = map[string]bool{
	"script": true, "replace": true, "exclude": true, "index": true,
	"overrides": true, "resolutions": true, "pnpm.overrides": true,
}

// Notable is whether a reviewer reads the change first: an entry that was not
// removed and comes from outside the registry or from a scope that rewrites or
// runs things, such as an install script, a replace or an override.
func (d DependencyChange) Notable() bool {
	if d.Change == DependencyRemoved {
		return false
	}
	switch d.Source {
	case SourceGit, SourceURL, SourcePath, SourceAlias, SourceAltRegistry:
		return true
	}
	return notableScopes[d.Scope] || strings.HasPrefix(d.Scope, "patch.")
}
