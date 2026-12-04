package manifest

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strings"

	"github.com/scoutbin/review/internal/change"
	"github.com/scoutbin/review/internal/text"
)

// pythonName is the name of a distribution as PEP 503 normalises it: lowercase,
// with each run of "-", "_" and "." as one "-".
func pythonName(s string) string {
	var b strings.Builder
	sep := false
	for _, r := range strings.ToLower(s) {
		if r == '-' || r == '_' || r == '.' {
			sep = true
			continue
		}
		if sep {
			b.WriteByte('-')
			sep = false
		}
		b.WriteRune(r)
	}
	if sep {
		b.WriteByte('-')
	}
	return b.String()
}

// splitName cuts a requirement into its name, which starts and ends with a
// letter or digit, and the rest with leading blanks removed.
func splitName(s string) (name, rest string, ok bool) {
	end := 0
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
			end = i + 1
		case (c == '.' || c == '-' || c == '_') && i > 0:
		default:
			i = len(s)
		}
	}
	if end == 0 {
		return "", "", false
	}
	return s[:end], strings.TrimLeft(s[end:], " \t"), true
}

// stripComment drops a comment: a "#" at the start or after a blank.
func stripComment(s string) string {
	for i := 0; i < len(s); i++ {
		if s[i] == '#' && (i == 0 || s[i-1] == ' ' || s[i-1] == '\t') {
			return s[:i]
		}
	}
	return s
}

// stripHashes drops the --hash options of a line.
func stripHashes(s string) string {
	fields := strings.Fields(s)
	kept := fields[:0]
	skip := false
	for _, f := range fields {
		switch {
		case skip:
			skip = false
		case f == "--hash":
			skip = true
		case strings.HasPrefix(f, "--hash="):
		default:
			kept = append(kept, f)
		}
	}
	return strings.Join(kept, " ")
}

// locates is whether a requirement line is a URL or a path, not a name.
func locates(s string) bool {
	s = strings.ToLower(s)
	return strings.Contains(s, "://") || slices.ContainsFunc(
		[]string{"git+", "git@", "file:", "./", "../", "/", "~/"}, func(p string) bool { return strings.HasPrefix(s, p) })
}

// pythonSource tells where a URL or path of a requirement points.
func pythonSource(s string) string {
	s = strings.ToLower(s)
	switch {
	case strings.HasPrefix(s, "git+"), strings.HasPrefix(s, "git@"), strings.HasPrefix(s, "ssh://"):
		return change.SourceGit
	case strings.Contains(s, "://") && !strings.HasPrefix(s, "file:"):
		return change.SourceURL
	}
	return change.SourcePath
}

// maxLine bounds a line that is parsed. A longer one is one entry that is named
// by its first bytes and keeps the whole text as its spec, so it is reported
// and compared without the cost of the patterns.
const maxLine = 1 << 10

// longEntry keeps a line over maxLine as one entry. The spec holds its start
// and a digest of all of it, so a change anywhere still shows.
func longEntry(scope, s string) entry {
	sum := sha256.Sum256([]byte(s))
	return entry{scope: scope, name: text.Clip(s, 64), spec: text.Clip(s, 256) + " sha256:" + hex.EncodeToString(sum[:6])}
}

// requirement reads a PEP 508 requirement: a name, extras, a specifier or
// "@ url", and a marker. The spec is all of it after the name.
func requirement(scope, s string) entry {
	s = strings.TrimSpace(s)
	if len(s) > maxLine {
		return longEntry(scope, s)
	}
	name, rest, ok := splitName(s)
	if !ok {
		return entry{scope: scope, name: s}
	}
	e := entry{scope: scope, name: pythonName(name), spec: rest}
	if url, ok := strings.CutPrefix(rest, "@"); ok {
		e.source = pythonSource(strings.TrimSpace(url))
	}
	return e
}

// requirements reads a pip requirements file: requirements, options that
// choose an index or include a file, and editable installs. Hashes are left
// out of the spec.
func requirements(data []byte) ([]entry, error) {
	var out []entry
	for _, line := range logicalLines(string(data)) {
		if len(line) > maxLine {
			out = append(out, longEntry("requirements", strings.TrimSpace(line)))
			continue
		}
		line = strings.TrimSpace(stripHashes(stripComment(line)))
		if line == "" {
			continue
		}
		out = append(out, requirementLine(line))
		if len(out) > change.MaxEntries {
			return nil, errTooMany
		}
	}
	return out, nil
}

// logicalLines joins lines that end in a backslash.
func logicalLines(s string) []string {
	var out []string
	var cur strings.Builder
	for _, line := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
		if head, ok := strings.CutSuffix(line, `\`); ok {
			cur.WriteString(head + " ")
			continue
		}
		cur.WriteString(line)
		out = append(out, cur.String())
		cur.Reset()
	}
	if cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out
}

func requirementLine(line string) entry {
	if !strings.HasPrefix(line, "-") {
		return locator("requirements", line)
	}
	opt, val, _ := strings.Cut(line, " ")
	if o, v, ok := strings.Cut(opt, "="); ok {
		opt, val = o, v+" "+val
	}
	val = strings.TrimSpace(val)
	switch opt {
	case "-e", "--editable":
		return locator("editable", val)
	case "-r", "--requirement", "-c", "--constraint":
		return entry{scope: "include", name: val}
	case "-i", "--index-url", "--extra-index-url", "-f", "--find-links":
		return entry{scope: "index", name: opt, spec: val, source: change.SourceURL}
	}
	return entry{scope: "option", name: opt, spec: val}
}

// locator reads a line that is a URL, a path or a requirement. A URL or path
// takes the name of its egg fragment, else its own text.
func locator(scope, s string) entry {
	if _, rest, ok := splitName(s); !locates(s) || ok && strings.HasPrefix(rest, "@") {
		return requirement(scope, s)
	}
	name := s
	if _, egg, ok := strings.Cut(s, "#egg="); ok {
		egg, _, _ = strings.Cut(egg, "&")
		name = pythonName(egg)
	}
	return entry{scope: scope, name: name, spec: s, source: pythonSource(s)}
}

// pyproject reads PEP 621 dependencies, dependency groups, build requirements,
// Poetry dependency tables and uv sources.
func pyproject(data []byte) ([]entry, error) {
	doc, err := toml(data)
	if err != nil {
		return nil, err
	}
	var out []entry
	list := func(scope string, v any) {
		items, _ := v.([]any)
		for _, it := range items {
			if s, ok := it.(string); ok {
				out = append(out, requirement(scope, s))
			}
		}
	}
	project := table(doc["project"])
	list("dependencies", project["dependencies"])
	for extra, v := range table(project["optional-dependencies"]) {
		list("optional-dependencies."+extra, v)
	}
	for group, v := range table(doc["dependency-groups"]) {
		list("dependency-groups."+group, v)
	}
	list("build-system.requires", table(doc["build-system"])["requires"])

	poetry := table(table(doc["tool"])["poetry"])
	out = poetryEntries(out, "poetry.dependencies", table(poetry["dependencies"]))
	out = poetryEntries(out, "poetry.dev-dependencies", table(poetry["dev-dependencies"]))
	for group, v := range table(poetry["group"]) {
		out = poetryEntries(out, "poetry.group."+group, table(table(v)["dependencies"]))
	}
	uv := table(table(doc["tool"])["uv"])
	list("tool.uv.dev-dependencies", uv["dev-dependencies"])
	out = poetryEntries(out, "tool.uv.sources", table(uv["sources"]))
	if len(out) > change.MaxEntries {
		return nil, errTooMany
	}
	return out, nil
}

// poetryEntries adds the entries of a table of name to version or table pairs.
func poetryEntries(out []entry, scope string, t map[string]any) []entry {
	for name, v := range t {
		spec, source, _ := dependencySpec(v)
		out = append(out, entry{scope: scope, name: pythonName(name), spec: spec, source: source})
	}
	return out
}
