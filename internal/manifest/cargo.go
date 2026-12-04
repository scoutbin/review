package manifest

import (
	"cmp"
	"strings"

	"github.com/scoutbin/review/internal/change"
)

var cargoSections = []string{"dependencies", "dev-dependencies", "build-dependencies"}

// cargoToml reads the dependency tables of a crate or workspace, the tables
// for a target, and the patch and replace tables that swap a crate.
func cargoToml(data []byte) ([]entry, error) {
	doc, err := toml(data)
	if err != nil {
		return nil, err
	}
	var out []entry
	for _, s := range cargoSections {
		out = tableEntries(out, s, table(doc[s]))
	}
	out = tableEntries(out, "workspace.dependencies", table(table(doc["workspace"])["dependencies"]))
	for target, v := range table(doc["target"]) {
		for _, s := range cargoSections {
			out = tableEntries(out, "target."+target+"."+s, table(table(v)[s]))
		}
	}
	for registry, v := range table(doc["patch"]) {
		out = tableEntries(out, "patch."+registry, table(v))
	}
	out = tableEntries(out, "replace", table(doc["replace"]))
	if len(out) > change.MaxEntries {
		return nil, errTooMany
	}
	return out, nil
}

// tableEntries adds one entry for each dependency of a table, named by its
// package when the key renames it.
func tableEntries(out []entry, scope string, t map[string]any) []entry {
	for name, v := range t {
		spec, source, pkg := dependencySpec(v)
		out = append(out, entry{scope: scope, name: cmp.Or(pkg, name), spec: spec, source: source})
	}
	return out
}

func table(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func str(v any) string {
	s, _ := v.(string)
	return s
}

// dependencySpec reads a dependency of Cargo, Poetry or uv: a version string or
// a table with a version and where the package comes from. Features and other
// settings are not part of the spec.
func dependencySpec(v any) (spec, source, pkg string) {
	t, ok := v.(map[string]any)
	if !ok {
		s := str(v)
		return s, specSource(s), ""
	}
	var where string
	switch {
	case str(t["git"]) != "":
		source, where = change.SourceGit, str(t["git"])
		for _, ref := range []string{"rev", "tag", "branch"} {
			if r := str(t[ref]); r != "" {
				where += "#" + r
				break
			}
		}
	case str(t["path"]) != "":
		source, where = change.SourcePath, str(t["path"])
	case str(t["url"]) != "":
		source, where = change.SourceURL, str(t["url"])
	case str(t["registry"]) != "":
		source, where = change.SourceAltRegistry, "registry "+str(t["registry"])
	case t["workspace"] == literal("true"):
		source, where = change.SourceWorkspace, "workspace"
	}
	spec = strings.TrimSpace(str(t["version"]) + " " + where)
	return spec, source, str(t["package"])
}
