package manifest

import (
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"

	"github.com/scoutbin/review/internal/change"
)

var npmGroups = []string{"dependencies", "devDependencies", "peerDependencies", "optionalDependencies"}

// installScripts run when a package is installed or prepared.
var installScripts = []string{"preinstall", "install", "postinstall", "prepare", "prepublish"}

// maxOverrideDepth bounds how deep an overrides tree is followed.
const maxOverrideDepth = 8

func packageJSON(data []byte) ([]entry, error) {
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	if doc == nil {
		return nil, errors.New("not an object")
	}
	var out []entry
	for _, g := range npmGroups {
		for name, v := range object(doc[g]) {
			spec := scalar(v)
			out = append(out, entry{scope: g, name: name, spec: spec, source: specSource(spec)})
		}
	}
	for _, key := range []string{"bundleDependencies", "bundledDependencies"} {
		if names, ok := doc[key].([]any); ok {
			for _, n := range names {
				out = append(out, entry{scope: "bundleDependencies", name: scalar(n)})
			}
		}
	}
	scripts := object(doc["scripts"])
	for _, name := range installScripts {
		if v, ok := scripts[name]; ok {
			out = append(out, entry{scope: "script", name: name, spec: scalar(v)})
		}
	}
	out = flatten(out, "overrides", "", doc["overrides"], 0)
	out = flatten(out, "resolutions", "", doc["resolutions"], 0)
	out = flatten(out, "pnpm.overrides", "", object(doc["pnpm"])["overrides"], 0)
	if len(out) > change.MaxEntries {
		return nil, errTooMany
	}
	return out, nil
}

// flatten lists an overrides tree as one entry per leaf, named by the path of
// keys from the root joined with " > ".
func flatten(out []entry, scope, prefix string, v any, depth int) []entry {
	m, ok := v.(map[string]any)
	if !ok || depth > maxOverrideDepth {
		return out
	}
	for _, k := range slices.Sorted(maps.Keys(m)) {
		name := strings.TrimPrefix(prefix+" > "+k, " > ")
		switch child := m[k].(type) {
		case map[string]any:
			if self, ok := child["."]; ok {
				out = append(out, entry{scope: scope, name: name, spec: scalar(self), source: specSource(scalar(self))})
			}
			delete(child, ".")
			out = flatten(out, scope, name, child, depth+1)
		default:
			spec := scalar(child)
			out = append(out, entry{scope: scope, name: name, spec: spec, source: specSource(spec)})
		}
	}
	return out
}

func object(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

// scalar is a JSON value as text: a string as it is, anything else as JSON.
func scalar(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	b, _ := json.Marshal(v)
	return string(b)
}
