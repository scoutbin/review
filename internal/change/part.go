package change

import "strings"

// Part is a piece of a line of text: fixed wording of review, or a value that
// comes from the change, which a renderer sets apart.
type Part struct {
	Text  string
	Value bool
}

// Parts is a line of text in pieces. Its string is the pieces joined.
type Parts []Part

// Plain appends fixed wording.
func (p Parts) Plain(s string) Parts {
	if s == "" {
		return p
	}
	return append(p, Part{Text: s})
}

// Value appends text that comes from the change.
func (p Parts) Value(s string) Parts {
	if s == "" {
		return p
	}
	return append(p, Part{Text: s, Value: true})
}

func (p Parts) String() string {
	var b strings.Builder
	for _, x := range p {
		b.WriteString(x.Text)
	}
	return b.String()
}
