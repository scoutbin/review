package manifest

import (
	"strconv"
	"strings"

	"github.com/scoutbin/review/internal/change"
)

// goMod reads the require, replace and exclude directives and the go and
// toolchain lines. A require marked indirect is in its own scope, so a module
// that stops being direct is a removal and an addition.
func goMod(data []byte) ([]entry, error) {
	var out []entry
	block := ""
	for _, line := range strings.Split(string(data), "\n") {
		code, comment, _ := strings.Cut(line, "//")
		fields := strings.Fields(code)
		for i, f := range fields {
			fields[i] = unquote(f)
		}
		if len(fields) == 0 {
			continue
		}
		verb := block
		switch {
		case block != "" && fields[0] == ")":
			block = ""
			continue
		case block == "" && len(fields) == 2 && fields[1] == "(":
			block = fields[0]
			continue
		case block == "":
			verb, fields = fields[0], fields[1:]
		}
		if e, ok := goEntry(verb, fields, strings.Contains(comment, "indirect")); ok {
			out = append(out, e)
			if len(out) > change.MaxEntries {
				return nil, errTooMany
			}
		}
	}
	return out, nil
}

func goEntry(verb string, f []string, indirect bool) (entry, bool) {
	switch {
	case verb == "go" && len(f) == 1, verb == "toolchain" && len(f) == 1:
		return entry{scope: verb, name: verb, spec: f[0]}, true
	case verb == "require" && len(f) == 2:
		scope := "require"
		if indirect {
			scope = "indirect"
		}
		return entry{scope: scope, name: f[0], spec: f[1]}, true
	case verb == "exclude" && len(f) == 2:
		return entry{scope: "exclude", name: f[0] + " " + f[1]}, true
	case verb == "replace":
		var left, right []string
		for i, tok := range f {
			if tok == "=>" {
				left, right = f[:i], f[i+1:]
				break
			}
		}
		if len(left) == 0 || len(left) > 2 || len(right) == 0 || len(right) > 2 {
			return entry{}, false
		}
		e := entry{scope: "replace", name: strings.Join(left, " "), spec: strings.Join(right, " ")}
		if len(right) == 1 {
			e.source = change.SourcePath
		}
		return e, true
	}
	return entry{}, false
}

func unquote(s string) string {
	if len(s) > 1 && (s[0] == '"' || s[0] == '`') {
		if u, err := strconv.Unquote(s); err == nil {
			return u
		}
	}
	return s
}
