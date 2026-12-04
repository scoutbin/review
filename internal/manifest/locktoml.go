package manifest

import (
	"bytes"
	"strings"

	"github.com/scoutbin/review/internal/change"
)

// maxTOMLTables bounds the table headers of a lockfile.
const maxTOMLTables = 2 * change.MaxLockEntries

// lockPackages parses a TOML lockfile and returns its [[package]] tables. The
// packages and the table headers are counted before the parse, which keeps a
// whole document in memory.
func lockPackages(data []byte) ([]any, error) {
	if bytes.Count(data, []byte("[[package]]")) > change.MaxLockEntries || bytes.Count(data, []byte("\n["))+1 > maxTOMLTables {
		return nil, ErrTooMany
	}
	doc, err := toml(data)
	if err != nil {
		return nil, ErrInvalid
	}
	pkgs, _ := doc["package"].([]any)
	return pkgs, nil
}

// cargoLock reads the [[package]] tables of Cargo.lock. A package without a
// source is a member of the workspace or a path dependency.
func cargoLock(data []byte) ([]entry, error) {
	pkgs, err := lockPackages(data)
	if err != nil {
		return nil, err
	}
	var out []entry
	for _, p := range pkgs {
		t := table(p)
		e := entry{scope: lockScope, name: str(t["name"]), spec: str(t["version"]), hash: str(t["checksum"])}
		e.source, e.origin = cargoSource(str(t["source"]))
		out = append(out, e)
	}
	return out, nil
}

// cargoSource tells where a Cargo.lock source points: empty for crates.io, in
// its git and its sparse form.
func cargoSource(s string) (source, origin string) {
	switch {
	case s == "":
		return change.SourceWorkspace, ""
	case s == "registry+https://github.com/rust-lang/crates.io-index", s == "sparse+https://index.crates.io/":
		return "", ""
	case strings.HasPrefix(s, "git+"):
		return change.SourceGit, cleanURL(strings.TrimPrefix(s, "git+"))
	case strings.HasPrefix(s, "registry+"), strings.HasPrefix(s, "sparse+"):
		_, rest, _ := strings.Cut(s, "+")
		return change.SourceAltRegistry, hostOf(rest)
	}
	return change.SourceURL, cleanURL(s)
}

// pythonLock reads the [[package]] tables of poetry.lock and uv.lock. Poetry
// describes a source as a table with a type, uv as a key such as registry or
// git.
func pythonLock(data []byte) ([]entry, error) {
	pkgs, err := lockPackages(data)
	if err != nil {
		return nil, err
	}
	var out []entry
	for _, p := range pkgs {
		t := table(p)
		e := entry{scope: lockScope, name: pythonName(str(t["name"])), spec: str(t["version"])}
		e.source, e.origin = pythonLockSource(table(t["source"]))
		out = append(out, e)
	}
	return out, nil
}

// pythonIndexes are the default index of Python packages and its files.
var pythonIndexes = map[string]bool{"pypi.org": true, "files.pythonhosted.org": true}

func pythonLockSource(t map[string]any) (source, origin string) {
	registry := func(raw string) (string, string) {
		if host := hostOf(raw); !pythonIndexes[host] {
			return change.SourceAltRegistry, host
		}
		return "", ""
	}
	switch kind := str(t["type"]); {
	case kind == "git":
		return change.SourceGit, cleanURL(str(t["url"]) + "#" + str(t["resolved_reference"]))
	case kind == "directory", kind == "file":
		return change.SourcePath, str(t["url"])
	case kind == "url":
		return change.SourceURL, cleanURL(str(t["url"]))
	case kind == "legacy":
		return registry(str(t["url"]))
	case str(t["git"]) != "":
		return change.SourceGit, cleanURL(str(t["git"]))
	case str(t["registry"]) != "":
		return registry(str(t["registry"]))
	case str(t["url"]) != "":
		return change.SourceURL, cleanURL(str(t["url"]))
	case str(t["path"]) != "":
		return change.SourcePath, str(t["path"])
	case str(t["directory"]) != "":
		return change.SourcePath, str(t["directory"])
	case str(t["editable"]) != "", str(t["virtual"]) != "":
		return change.SourceWorkspace, ""
	}
	return "", ""
}
