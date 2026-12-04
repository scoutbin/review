package manifest

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"

	"github.com/scoutbin/review/internal/change"
)

// maxLockDepth bounds how deep the dependency tree of a version 1 lockfile is
// followed.
const maxLockDepth = 64

// jsonObject reads the object at the decoder, one key at a time. field must
// read the value of its key.
func jsonObject(dec *json.Decoder, field func(key string) error) error {
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return ErrInvalid
	}
	for dec.More() {
		t, err := dec.Token()
		key, ok := t.(string)
		if err != nil || !ok {
			return ErrInvalid
		}
		if err := field(key); err != nil {
			return err
		}
	}
	if _, err := dec.Token(); err != nil {
		return ErrInvalid
	}
	return nil
}

func skipValue(dec *json.Decoder) error {
	var raw json.RawMessage
	if err := dec.Decode(&raw); err != nil {
		return ErrInvalid
	}
	return nil
}

func decodeString(dec *json.Decoder, s *string) error {
	if err := dec.Decode(s); err != nil {
		return ErrInvalid
	}
	return nil
}

type npmPackage struct {
	Name      string `json:"name"`
	Version   string `json:"version"`
	Resolved  string `json:"resolved"`
	Integrity string `json:"integrity"`
	Link      bool   `json:"link"`
}

// packageLock reads package-lock.json and npm-shrinkwrap.json as a stream, so
// that memory follows the packages kept and not the size of the file. It reads
// the packages of a version 2 or 3 lockfile, or the dependencies of a version
// 1 one, which a version 2 file repeats.
func packageLock(data []byte) ([]entry, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	var packages, tree []entry
	var links []int
	var versioned, flat bool
	paths := map[string]bool{}
	err := jsonObject(dec, func(key string) error {
		switch key {
		case "lockfileVersion":
			versioned = true
		case "packages":
			flat = true
			return jsonObject(dec, func(p string) error {
				var pkg npmPackage
				if err := dec.Decode(&pkg); err != nil {
					return ErrInvalid
				}
				paths[p] = true
				if p == "" {
					return nil
				}
				e := npmEntry(p, pkg)
				if pkg.Link {
					links = append(links, len(packages))
				}
				if packages = append(packages, e); len(packages) > change.MaxLockEntries {
					return ErrTooMany
				}
				return nil
			})
		case "dependencies":
			if !flat {
				return npmTree(dec, 0, &tree)
			}
		}
		return skipValue(dec)
	})
	if err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF || !versioned {
		return nil, ErrInvalid
	}
	if !flat {
		return tree, nil
	}
	for _, i := range links {
		if paths[packages[i].origin] {
			packages[i].source, packages[i].origin = change.SourceWorkspace, ""
		}
	}
	return packages, nil
}

// npmEntry is a package of the flat map of a lockfile, by its path. A package
// outside node_modules is a workspace member, and a link points at one.
func npmEntry(p string, pkg npmPackage) entry {
	name := pkg.Name
	i := strings.LastIndex(p, "node_modules/")
	nested := i >= 0
	if name == "" {
		name = p
		if nested {
			name = p[i+len("node_modules/"):]
		}
	}
	e := entry{scope: lockScope, name: name, spec: pkg.Version, hash: pkg.Integrity}
	switch {
	case pkg.Link:
		e.source, e.origin = change.SourcePath, pkg.Resolved
	case !nested:
		e.source = change.SourceWorkspace
	default:
		e.source, e.origin = npmSource(pkg.Resolved)
	}
	return e
}

// npmTree reads the nested dependencies of a version 1 lockfile.
func npmTree(dec *json.Decoder, depth int, out *[]entry) error {
	if depth > maxLockDepth {
		return ErrInvalid
	}
	return jsonObject(dec, func(name string) error {
		var version, resolved, integrity string
		err := jsonObject(dec, func(key string) error {
			switch key {
			case "version":
				return decodeString(dec, &version)
			case "resolved":
				return decodeString(dec, &resolved)
			case "integrity":
				return decodeString(dec, &integrity)
			case "dependencies":
				return npmTree(dec, depth+1, out)
			}
			return skipValue(dec)
		})
		if err != nil {
			return err
		}
		e := entry{scope: lockScope, name: name, spec: version, hash: integrity}
		e.source, e.origin = npmSource(resolved)
		if resolved == "" {
			if e.source = specSource(version); e.source != "" {
				e.origin = redact(version)
			}
		}
		if *out = append(*out, e); len(*out) > change.MaxLockEntries {
			return ErrTooMany
		}
		return nil
	})
}
