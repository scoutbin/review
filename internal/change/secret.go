package change

import (
	"slices"

	"github.com/scoutbin/review/internal/patch"
	"github.com/scoutbin/review/internal/secret"
)

// MaxSecrets bounds the findings kept. Later ones are counted in
// Change.SecretsUnlisted, and every credential is masked all the same.
const MaxSecrets = 5000

// Secret is a credential on an added line. It never holds the credential:
// Prefix is the part of the format that every credential of the detector
// shares, and Size its length, 0 for a private key. Test is set for a file
// that is a test file.
type Secret struct {
	Path     string
	Line     int
	Detector string
	Prefix   string
	Size     int
	Test     bool
}

// masker walks the hunks of one file. Hunks and lines are copied on the first
// change, so the file it was given is never written to.
type masker struct {
	file     patch.File
	test     bool
	found    []Secret
	limit    int
	over     int
	inKey    bool
	inBody   bool
	contexts map[*patch.Context]*patch.Context
}

// maskSecrets returns f with every credential masked in its lines, its
// context lines and its hunk headers, and the credentials found on its added
// lines. A private key header that stands alone masks the lines below it up to
// the end of the key. A key line out of sight of its header is masked by its
// shape, so a diff that edits a key in the middle shows none of it. It keeps
// at most limit findings and counts the rest in over.
func maskSecrets(f patch.File, limit int) (file patch.File, found []Secret, over int) {
	m := masker{file: f, test: IsTest(f.Path), limit: limit}
	var hunks []patch.Hunk
	for i, h := range f.Hunks {
		if masked, ok := m.hunk(h); ok {
			if hunks == nil {
				hunks = slices.Clone(f.Hunks)
			}
			hunks[i] = masked
		}
	}
	if hunks != nil {
		f.Hunks = hunks
	}
	return f, m.found, m.over
}

func (m *masker) hunk(h patch.Hunk) (patch.Hunk, bool) {
	m.inKey, m.inBody, m.contexts = false, false, map[*patch.Context]*patch.Context{}
	var lines []patch.Line
	for i, l := range h.Lines {
		masked := l
		masked.Before = m.context(l.Before)
		masked.Text = m.text(l.Text, l.Added, l.Num)
		masked.After = m.context(l.After)
		if masked.Text != l.Text || masked.Before != l.Before || masked.After != l.After {
			if lines == nil {
				lines = slices.Clone(h.Lines)
			}
			lines[i] = masked
		}
	}
	changed := lines != nil
	if changed {
		h.Lines = lines
	}
	if ms := secret.Find(h.Context); len(ms) > 0 {
		h.Context, changed = secret.Redact(h.Context, ms), true
	}
	return h, changed
}

// context masks an unchanged line once, though two runs may share it.
func (m *masker) context(c *patch.Context) *patch.Context {
	if c == nil {
		return nil
	}
	if masked, ok := m.contexts[c]; ok {
		return masked
	}
	masked := c
	if text := m.text(c.Text, false, 0); text != c.Text {
		copied := *c
		copied.Text = text
		masked = &copied
	}
	m.contexts[c] = masked
	return masked
}

// text masks one line, and records its credentials when it was added.
func (m *masker) text(s string, added bool, num int) string {
	if m.inKey {
		if m.inKey = !secret.IsKeyEnd(s); m.inKey {
			return secret.Placeholder(secret.PrivateKey)
		}
		return s
	}
	// A full width key line starts a body, and a shorter one after it is the
	// padded last line.
	if body, full := secret.KeyBody(s); full || body && m.inBody {
		m.inBody = true
		return secret.Placeholder(secret.PrivateKey)
	}
	m.inBody = false
	ms := secret.Find(s)
	if len(ms) == 0 {
		return s
	}
	for _, x := range ms {
		switch {
		case !added:
		case len(m.found) < m.limit:
			m.found = append(m.found, Secret{m.file.Path, num, x.Detector, x.Prefix, x.Size, m.test})
		default:
			m.over++
		}
		m.inKey = m.inKey || x.Block
	}
	return secret.Redact(s, ms)
}
