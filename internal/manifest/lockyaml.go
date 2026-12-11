package manifest

import (
	"strconv"
	"strings"

	"github.com/scoutbin/review/internal/change"
)

// yamlScalar is a value without its surrounding blanks and quotes.
func yamlScalar(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && (s[0] == '\'' || s[0] == '"') && s[len(s)-1] == s[0] {
		if s[0] == '"' {
			if u, err := strconv.Unquote(s); err == nil {
				return u
			}
		}
		return s[1 : len(s)-1]
	}
	return s
}

// pnpmResolution is the resolution of a package in pnpm-lock.yaml.
type pnpmResolution map[string]string

// pnpmLock reads the keys of the packages section of pnpm-lock.yaml and the
// resolution of each, line by line: there is no YAML parser, and pnpm writes
// these lines in a fixed shape. The resolution is a flow mapping on one line
// a flow mapping on the lines under it, or a block of keys under it. Anything else in the file is skipped.
func pnpmLock(data []byte) ([]entry, error) {
	var out []entry
	var major = -1
	var inPackages bool
	var keyIndent, resIndent = -1, -1
	var key string
	var res pnpmResolution
	var flow strings.Builder
	flush := func() {
		if key != "" {
			out = append(out, pnpmEntry(key, major, res))
		}
		key, res, resIndent = "", nil, -1
		flow.Reset()
	}
	for line := range strings.Lines(string(data)) {
		line = strings.TrimRight(line, "\r\n")
		body := strings.TrimLeft(line, " ")
		if body == "" || body[0] == '#' {
			continue
		}
		indent := len(line) - len(body)
		if indent == 0 {
			flush()
			inPackages = false
			switch v, ok := strings.CutPrefix(line, "lockfileVersion:"); {
			case ok:
				major, _ = strconv.Atoi(strings.SplitN(yamlScalar(v), ".", 2)[0])
			case line == "packages:":
				inPackages, keyIndent = true, -1
			}
			continue
		}
		if !inPackages {
			continue
		}
		if keyIndent < 0 {
			keyIndent = indent
		}
		switch {
		case indent == keyIndent:
			flush()
			k, ok := strings.CutSuffix(strings.TrimRight(body, " "), ":")
			if !ok {
				return nil, ErrInvalid
			}
			key, res = yamlScalar(k), pnpmResolution{}
		case indent > keyIndent && key != "":
			if v, ok := strings.CutPrefix(body, "resolution:"); ok {
				if v = strings.TrimSpace(v); v == "" {
					resIndent = indent
				} else {
					for k, val := range flowMap(v) {
						res[k] = val
					}
				}
			} else if resIndent >= 0 && indent > resIndent {
				if flow.Len() > 0 || body[0] == '{' {
					flow.WriteString(body + " ")
					if strings.HasSuffix(strings.TrimSpace(body), "}") {
						for k, val := range flowMap(flow.String()) {
							res[k] = val
						}
						flow.Reset()
					}
				} else if k, v, ok := strings.Cut(body, ":"); ok {
					res[strings.TrimSpace(k)] = yamlScalar(v)
				}
			} else {
				resIndent = -1
			}
		}
		if len(out) > change.MaxLockEntries {
			return nil, ErrTooMany
		}
	}
	flush()
	if major < 0 {
		return nil, ErrInvalid
	}
	return out, nil
}

// flowMap reads a one-line YAML flow mapping, such as {integrity: sha512-x,
// tarball: https://host/x.tgz}.
func flowMap(s string) map[string]string {
	s = strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(s), "{"), "}")
	m := map[string]string{}
	for part := range strings.SplitSeq(s, ", ") {
		if k, v, ok := strings.Cut(part, ": "); ok {
			m[strings.TrimSpace(k)] = yamlScalar(v)
		}
	}
	return m
}

func pnpmEntry(key string, major int, res pnpmResolution) entry {
	name, version := pnpmKey(key, major)
	e := entry{scope: lockScope, name: name, spec: version, hash: res["integrity"]}
	switch {
	case res["type"] == "git" || res["repo"] != "":
		e.source, e.origin = change.SourceGit, cleanURL(res["repo"]+"#"+res["commit"])
	case res["type"] == "directory" || res["directory"] != "":
		e.source, e.origin = change.SourcePath, res["directory"]
	default:
		e.source, e.origin = npmSource(res["tarball"])
	}
	return e
}

// pnpmKey splits the key of a package into name and version. A version 6 or 9
// key reads name@version with the peers in brackets after it, and an older one
// /name/version_peers.
func pnpmKey(key string, major int) (name, version string) {
	k := strings.TrimPrefix(key, "/")
	if major < 6 {
		i := strings.LastIndex(k, "/")
		if i <= 0 {
			return k, ""
		}
		version, _, _ = strings.Cut(k[i+1:], "_")
		return k[:i], version
	}
	if i := strings.Index(k, "("); i > 0 {
		k = k[:i]
	}
	i := strings.Index(k[min(1, len(k)):], "@")
	if i < 0 {
		return k, ""
	}
	return k[:i+1], k[i+2:]
}

// yarnPackage is one entry of yarn.lock while it is read.
type yarnPackage struct {
	header, version, resolved, resolution, hash string
}

// yarnLock reads yarn.lock, both the classic format and the berry one, line
// by line: an entry is a header at column 0 and fields at an indent of two.
func yarnLock(data []byte) ([]entry, error) {
	var out []entry
	var cur *yarnPackage
	flush := func() {
		if cur != nil && cur.version != "" && cur.header != "__metadata" {
			out = append(out, yarnEntry(*cur))
		}
		cur = nil
	}
	for line := range strings.Lines(string(data)) {
		line = strings.TrimRight(line, "\r\n")
		switch {
		case strings.TrimSpace(line) == "" || line[0] == '#':
			continue
		case line[0] != ' ':
			flush()
			h, ok := strings.CutSuffix(line, ":")
			if !ok {
				return nil, ErrInvalid
			}
			cur = &yarnPackage{header: h}
		case cur == nil:
			return nil, ErrInvalid
		case strings.HasPrefix(line, "  ") && line[2] != ' ':
			key, rest, _ := strings.Cut(line[2:], " ")
			key = strings.TrimSuffix(key, ":")
			value := yamlScalar(rest)
			switch key {
			case "version":
				cur.version = value
			case "resolved":
				cur.resolved = value
			case "resolution":
				cur.resolution = value
			case "integrity", "checksum":
				cur.hash = value
			}
		}
		if len(out) > change.MaxLockEntries {
			return nil, ErrTooMany
		}
	}
	flush()
	return out, nil
}

func yarnEntry(p yarnPackage) entry {
	e := entry{scope: lockScope, spec: p.version, hash: p.hash}
	if p.resolution == "" {
		first, _, _ := strings.Cut(p.header, ", ")
		first = yamlScalar(first)
		e.name = first
		if i := strings.Index(first[min(1, len(first)):], "@"); i >= 0 {
			e.name = first[:i+1]
		}
		e.source, e.origin = npmSource(p.resolved)
		return e
	}
	e.name = p.resolution
	if i := strings.Index(p.resolution[min(1, len(p.resolution)):], "@"); i >= 0 {
		var protocol string
		e.name, protocol = p.resolution[:i+1], p.resolution[i+2:]
		switch {
		case hasPrefix(protocol, "npm:", "patch:"):
		case hasPrefix(protocol, "exec:"):
			e.source, e.origin = change.SourcePath, protocol
		default:
			if e.source = specSource(protocol); e.source != "" && e.source != change.SourceWorkspace {
				e.origin = cleanURL(protocol)
			}
		}
	}
	return e
}
