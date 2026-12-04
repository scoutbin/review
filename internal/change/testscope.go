package change

import (
	"cmp"
	"path"
	"slices"
	"strings"
)

// TestScope says what the test file p covers: the package at dir, or, for a
// file below a test directory, the packages whose path is dir joined with rel,
// where rel is the path from the test directory to the file and "." for none.
// ok is false when p is not a test file.
func TestScope(p string) (dir, rel string, ok bool) {
	var segs []string
	if d := path.Dir(p); d != "." {
		segs = strings.Split(d, "/")
	}
	for i := range segs {
		for _, d := range testDirs {
			if i+len(d) <= len(segs) && slices.Equal(segs[i:i+len(d)], d) {
				rel = path.Join(segs[i+len(d):]...)
				return cmp.Or(path.Join(segs[:i]...), "."), cmp.Or(rel, "."), true
			}
		}
	}
	if !IsTest(p) {
		return "", "", false
	}
	return path.Dir(p), ".", true
}

// Tested returns whether a test among the given files covers the package in a
// directory: a test file in it, or a test file below a test directory whose
// path from that directory ends the package path, as test/app/x_test.go covers
// internal/app.
func Tested(testFiles []string) func(pkg string) bool {
	type scope struct{ dir, rel string }
	scopes := map[scope]bool{}
	for _, f := range testFiles {
		if dir, rel, ok := TestScope(f); ok {
			scopes[scope{dir, rel}] = true
		}
	}
	return func(pkg string) bool {
		if scopes[scope{pkg, "."}] {
			return true
		}
		if pkg == "." {
			return false
		}
		segs := strings.Split(pkg, "/")
		for i := range segs {
			for j := i; j < len(segs); j++ {
				if scopes[scope{cmp.Or(path.Join(segs[:i]...), "."), path.Join(segs[j:]...)}] {
					return true
				}
			}
		}
		return false
	}
}
