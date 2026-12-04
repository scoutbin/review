package change

// ComplexityTotals sums the complexity of the changed functions of a change.
// Functions counts the measured ones and Unmeasured the others. Up and Down
// are the cyclomatic complexity gained and lost: an added function gains all
// of its own and a removed one loses all of it. MaxNesting is the deepest
// nesting among the functions that remain.
type ComplexityTotals struct {
	Functions, Unmeasured int
	Up, Down              int
	MaxNesting            int
}

// Complexity sums the complexity of the changed functions of c.
func (c Change) Complexity() ComplexityTotals {
	var t ComplexityTotals
	for _, f := range c.Files {
		for _, s := range f.Symbols {
			x := s.Complexity
			switch {
			case x == nil:
				continue
			case x.Unmeasured:
				t.Unmeasured++
				continue
			}
			t.Functions++
			var before, after int
			if x.Before != nil {
				before = x.Before.Cyclomatic
			}
			if x.After != nil {
				after = x.After.Cyclomatic
				t.MaxNesting = max(t.MaxNesting, x.After.Nesting)
			}
			t.Up += max(after-before, 0)
			t.Down += max(before-after, 0)
		}
	}
	return t
}
