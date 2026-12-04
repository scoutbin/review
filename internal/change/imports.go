package change

import (
	"path"
	"strings"

	"github.com/scoutbin/syntax/lang"
	"github.com/scoutbin/syntax/lang/golang"
	"github.com/scoutbin/syntax/lang/javascript"
	"github.com/scoutbin/syntax/lang/python"
	"github.com/scoutbin/syntax/lang/typescript"
)

// Imported collects the directories that the imports of test files reach.
// Languages other than Go, TypeScript, JavaScript and Python reach none.
type Imported struct {
	exact map[string]bool
	// goPaths are import paths that end with the directory they reach, and
	// pyPaths are dotted imports turned to paths that end the directory.
	goPaths, pyPaths []string
}

// Add records the imports of the test file p.
func (m *Imported) Add(p string, imports []string) {
	l, ok := lang.Detect(p, nil)
	if !ok {
		return
	}
	switch l.ID {
	case golang.ID:
		m.goPaths = append(m.goPaths, imports...)
	case typescript.ID, javascript.ID:
		for _, imp := range imports {
			if strings.HasPrefix(imp, "./") || strings.HasPrefix(imp, "../") {
				m.addResolved(path.Join(path.Dir(p), imp))
			}
		}
	case python.ID:
		for _, imp := range imports {
			m.addPython(p, imp)
		}
	}
}

func (m *Imported) addPython(p, imp string) {
	rest := strings.TrimLeft(imp, ".")
	dots := len(imp) - len(rest)
	target := strings.ReplaceAll(rest, ".", "/")
	if dots == 0 {
		m.pyPaths = append(m.pyPaths, target)
		if parent := path.Dir(target); parent != "." {
			m.pyPaths = append(m.pyPaths, parent)
		}
		return
	}
	base := path.Dir(p)
	for range dots - 1 {
		base = path.Join(base, "..")
	}
	m.addResolved(path.Join(base, target))
}

// addResolved covers a path that an import resolves to, as a directory and as
// the file in its parent.
func (m *Imported) addResolved(resolved string) {
	if resolved == ".." || strings.HasPrefix(resolved, "../") {
		return
	}
	if m.exact == nil {
		m.exact = map[string]bool{}
	}
	m.exact[resolved] = true
	m.exact[path.Dir(resolved)] = true
}

// Covers reports whether an import reaches the directory dir.
func (m *Imported) Covers(dir string) bool {
	if m.exact[dir] {
		return true
	}
	for _, p := range m.goPaths {
		if p == dir || strings.HasSuffix(p, "/"+dir) {
			return true
		}
	}
	for _, p := range m.pyPaths {
		if p == dir || strings.HasSuffix(dir, "/"+p) {
			return true
		}
	}
	return false
}
