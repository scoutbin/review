package patch

import (
	"strconv"
	"strings"
)

// unquote reads a path that git may have quoted with C escapes. It returns
// the path and what follows it. An unquoted path is the whole of s.
func unquote(s string) (path, rest string) {
	if !strings.HasPrefix(s, `"`) {
		return s, ""
	}
	for i := 1; i < len(s); i++ {
		switch s[i] {
		case '\\':
			i++
		case '"':
			if p, err := strconv.Unquote(s[:i+1]); err == nil {
				return p, s[i+1:]
			}
			return s[1:i], s[i+1:]
		}
	}
	return s, ""
}

// markerPath is the path of a --- or +++ line. git appends a tab to a path
// with a space, and diff -u appends a tab and a timestamp.
func markerPath(s, prefix string, git bool) string {
	p, _ := unquote(s)
	if !strings.HasPrefix(s, `"`) {
		p, _, _ = strings.Cut(p, "\t")
	}
	if git && p != devNull {
		p = strings.TrimPrefix(p, prefix)
	}
	return p
}

// splitGitHeader reads the two paths of a diff --git line. Both paths of a
// change that is not a rename are the same, which settles a path with spaces.
// The rename lines of a rename name the paths again.
func splitGitHeader(s string) (oldPath, newPath string) {
	if strings.HasPrefix(s, `"`) {
		first, rest := unquote(s)
		second, _ := unquote(strings.TrimPrefix(rest, " "))
		return strings.TrimPrefix(first, "a/"), strings.TrimPrefix(second, "b/")
	}
	for i := 0; i < len(s); i++ {
		if s[i] != ' ' {
			continue
		}
		left, right := s[:i], s[i+1:]
		if strings.HasPrefix(right, `"`) {
			right, _ = unquote(right)
		}
		if strings.TrimPrefix(left, "a/") == strings.TrimPrefix(right, "b/") {
			return strings.TrimPrefix(left, "a/"), strings.TrimPrefix(right, "b/")
		}
	}
	left, right, _ := strings.Cut(s, " ")
	return strings.TrimPrefix(left, "a/"), strings.TrimPrefix(right, "b/")
}

// plainBinary reads the paths of a diff -u line for a binary file.
func plainBinary(line string) (oldPath, newPath string, ok bool) {
	rest, ok := strings.CutPrefix(line, "Binary files ")
	if !ok {
		return "", "", false
	}
	rest, ok = strings.CutSuffix(rest, " differ")
	if !ok {
		return "", "", false
	}
	oldPath, newPath, ok = strings.Cut(rest, " and ")
	if newPath == devNull {
		newPath = oldPath
	}
	if oldPath == devNull {
		oldPath = newPath
	}
	if oldPath == newPath {
		oldPath = ""
	}
	return oldPath, newPath, ok
}
