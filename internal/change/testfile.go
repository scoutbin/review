package change

import (
	"path"
	"slices"
	"strings"
)

var (
	testFiles = []string{"*_test.go", "*.test.*", "*.spec.*", "test_*.py", "*_test.py", "*_test.*", "*_test", "test_*", "*Test.*", "*Test", "*Tests.*", "*Tests"}
	testDirs  = [][]string{{"src", "test"}, {"test"}, {"tests"}, {"__tests__"}, {"spec"}, {"specs"}}
)

// IsTest reports whether p is a test file by its name or sits in a test
// directory.
func IsTest(p string) bool {
	base := path.Base(p)
	for _, g := range testFiles {
		if ok, _ := path.Match(g, base); ok {
			return true
		}
	}
	dirs := strings.Split(path.Dir(p), "/")
	for _, d := range testDirs {
		for i := 0; i+len(d) <= len(dirs); i++ {
			if slices.Equal(dirs[i:i+len(d)], d) {
				return true
			}
		}
	}
	return false
}
