// Package secret finds credentials with a well-known prefix and format in a
// line of text, and masks them. A detector matches an exact prefix, a charset
// and a length, never an entropy or a name such as password, so a match is a
// credential of that service. The scan is linear: a position is tried only
// where a prefix starts, and a match reads at most its own length.
package secret

import (
	"strings"
)

// Match is a credential in a line. Start and End are byte offsets. Prefix is
// the part of the format that is the same in every credential of the detector.
// Size is the length of the credential, 0 for a private key, whose span runs
// to the end of the block header or the line. Block is set for a private key
// header that stands alone on its line: the lines that follow are its body.
type Match struct {
	Start, End int
	Detector   string
	Prefix     string
	Size       int
	Block      bool
}

// PrivateKey is the detector of a private key block.
const PrivateKey = "private-key"

type charset [256]bool

func chars(ranges, extra string) *charset {
	var c charset
	for i := 0; i+1 < len(ranges); i += 2 {
		for b := int(ranges[i]); b <= int(ranges[i+1]); b++ {
			c[b] = true
		}
	}
	for i := range len(extra) {
		c[extra[i]] = true
	}
	return &c
}

var (
	alnum    = chars("AZaz09", "")
	alnumDot = chars("AZaz09", "_")
	urlsafe  = chars("AZaz09", "_-")
	dashed   = chars("AZaz09", "-")
	base32   = chars("AZ27", "")
	base64   = chars("AZaz09", "+/")
	lowerHex = chars("af09", "")
	digits   = chars("09", "")
	lowerNum = chars("az09", "")
)

// part is a literal, or a run of between min and max bytes of a charset.
type part struct {
	lit      string
	set      *charset
	min, max int
}

func lit(s string) part             { return part{lit: s} }
func run(c *charset, n, m int) part { return part{set: c, min: n, max: m} }
func exact(c *charset, n int) part  { return run(c, n, n) }

// detector is one row of the table. A credential is one of the prefixes, then
// the parts in order, then a byte that is neither a letter, a digit nor a byte
// of the last part. Contains, when set, must be in what follows the prefix.
// Placeholder is a suffix of the documentation keys that are not credentials.
type detector struct {
	name        string
	prefixes    []string
	parts       []part
	contains    string
	placeholder string
}

// detectors is the one table of credentials review reports, in the order they
// are tried at a position.
var detectors = []detector{
	{name: "aws-access-key-id", prefixes: []string{"AKIA", "ASIA"}, parts: []part{exact(base32, 16)}, placeholder: "EXAMPLE"},
	{name: "github-token", prefixes: []string{"ghp_", "gho_", "ghu_", "ghs_", "ghr_"}, parts: []part{exact(alnum, 36)}},
	{name: "github-fine-grained-token", prefixes: []string{"github_pat_"}, parts: []part{exact(alnumDot, 82)}},
	{name: "gitlab-token", prefixes: []string{"glpat-"}, parts: []part{exact(urlsafe, 20)}},
	{name: "slack-token", prefixes: []string{"xoxb-", "xoxp-", "xoxa-", "xoxr-"}, parts: []part{run(dashed, 40, 100)}},
	{name: "slack-app-token", prefixes: []string{"xapp-"}, parts: []part{lit("1-"), run(alnum, 9, 12), lit("-"), run(digits, 10, 13), lit("-"), exact(lowerNum, 64)}},
	{name: "stripe-live-key", prefixes: []string{"sk_live_", "rk_live_"}, parts: []part{run(alnum, 24, 99)}},
	{name: "google-api-key", prefixes: []string{"AIza"}, parts: []part{exact(urlsafe, 35)}},
	{name: "anthropic-api-key", prefixes: []string{"sk-ant-"}, parts: []part{run(urlsafe, 80, 120)}},
	{name: "openai-api-key", prefixes: []string{"sk-"}, parts: []part{run(urlsafe, 40, 200)}, contains: "T3BlbkFJ"},
	{name: "npm-token", prefixes: []string{"npm_"}, parts: []part{exact(alnum, 36)}},
	{name: "pypi-token", prefixes: []string{"pypi-AgEIcHlwaS5vcmc"}, parts: []part{run(urlsafe, 50, 300)}},
	{name: "twilio-api-key", prefixes: []string{"SK"}, parts: []part{exact(lowerHex, 32)}},
	{name: "sendgrid-api-key", prefixes: []string{"SG."}, parts: []part{exact(urlsafe, 22), lit("."), exact(urlsafe, 43)}},
	{name: "shopify-token", prefixes: []string{"shpat_", "shpca_", "shppa_", "shpss_"}, parts: []part{exact(lowerHex, 32)}},
	{name: "azure-storage-key", prefixes: []string{"AccountKey="}, parts: []part{exact(base64, 86), lit("==")}},
	{name: "digitalocean-token", prefixes: []string{"dop_v1_"}, parts: []part{exact(lowerHex, 64)}},
}

// candidate is a detector and the prefix that starts it.
type candidate struct {
	d      *detector
	prefix string
}

// byFirst lists, for each first byte, the candidates in table order.
var byFirst = func() (t [256][]candidate) {
	for i := range detectors {
		for _, p := range detectors[i].prefixes {
			t[p[0]] = append(t[p[0]], candidate{&detectors[i], p})
		}
	}
	return t
}()

// Names lists the detectors in table order.
func Names() []string {
	names := make([]string, 0, len(detectors)+1)
	for _, d := range detectors {
		names = append(names, d.name)
	}
	return append(names, PrivateKey)
}

// span is the run of bytes of one charset that was last measured, so that the
// positions inside a long run share one measurement. Marker is where the
// marker of a detector was last found, from markerFrom on, or -1.
type span struct {
	set       *charset
	from, end int

	marker     string
	markerFrom int
	markerAt   int
}

// has reports whether marker is in line[pos:end].
func (s *span) has(line, marker string, pos, end int) bool {
	if s.marker != marker || pos < s.markerFrom || s.markerAt >= 0 && pos > s.markerAt {
		s.marker, s.markerFrom, s.markerAt = marker, pos, -1
		if i := strings.Index(line[pos:], marker); i >= 0 {
			s.markerAt = pos + i
		}
	}
	return s.markerAt >= 0 && s.markerAt+len(marker) <= end
}

// runEnd is where the run of set that holds pos ends.
func (s *span) runEnd(line string, set *charset, pos int) int {
	if s.set == set && pos >= s.from && pos <= s.end {
		return s.end
	}
	end := pos
	for end < len(line) && set[line[end]] {
		end++
	}
	s.set, s.from, s.end = set, pos, end
	return end
}

// Find returns the credentials of line, in order and without overlap.
func Find(line string) []Match {
	var out []Match
	var sp span
	for i := 0; i < len(line); {
		var m Match
		var ok bool
		switch {
		case line[i] == '-':
			m, ok = privateKey(line, i)
		case i == 0 || !isAlnum(line[i-1]):
			m, ok = table(line, i, &sp)
		}
		if ok {
			out = append(out, m)
			i = m.End
			continue
		}
		i++
	}
	return out
}

func isAlnum(b byte) bool { return alnum[b] }

func table(line string, i int, sp *span) (Match, bool) {
	for _, c := range byFirst[line[i]] {
		if !strings.HasPrefix(line[i:], c.prefix) {
			continue
		}
		if end, ok := c.d.read(line, i+len(c.prefix), sp); ok {
			return Match{Start: i, End: end, Detector: c.d.name, Prefix: c.prefix, Size: end - i}, true
		}
	}
	return Match{}, false
}

// read matches the parts of d from pos and returns where the credential ends.
func (d *detector) read(line string, pos int, sp *span) (int, bool) {
	start := pos
	var last *charset
	for _, p := range d.parts {
		if p.lit != "" {
			if !strings.HasPrefix(line[pos:], p.lit) {
				return 0, false
			}
			pos, last = pos+len(p.lit), nil
			continue
		}
		n := min(p.max, sp.runEnd(line, p.set, pos)-pos)
		if n < p.min {
			return 0, false
		}
		pos, last = pos+n, p.set
	}
	if pos < len(line) && (isAlnum(line[pos]) || last != nil && last[line[pos]]) {
		return 0, false
	}
	if d.contains != "" && !sp.has(line, d.contains, start, pos) {
		return 0, false
	}
	if d.placeholder != "" && strings.HasSuffix(line[start:pos], d.placeholder) {
		return 0, false
	}
	return pos, true
}

const (
	beginMarker = "-----BEGIN "
	endMarker   = "-----END "
)

// keyTypes are what may stand between BEGIN and PRIVATE KEY.
var keyTypes = []string{"", "RSA ", "DSA ", "EC ", "OPENSSH ", "ENCRYPTED ", "PGP "}

func privateKey(line string, i int) (Match, bool) {
	if !strings.HasPrefix(line[i:], beginMarker) {
		return Match{}, false
	}
	rest := line[i+len(beginMarker):]
	for _, t := range keyTypes {
		after, ok := strings.CutPrefix(rest, t+"PRIVATE KEY")
		if !ok {
			continue
		}
		var header int
		switch {
		case strings.HasPrefix(after, "-----"):
			header = len("-----")
		case strings.HasPrefix(after, " BLOCK-----"):
			header = len(" BLOCK-----")
		default:
			continue
		}
		headerEnd := len(line) - len(after) + header
		m := Match{Start: i, End: len(line), Detector: PrivateKey, Prefix: beginMarker}
		if j := strings.Index(line[headerEnd:], endMarker); j >= 0 {
			if k := strings.Index(line[headerEnd+j+len(endMarker):], "-----"); k >= 0 {
				m.End = headerEnd + j + len(endMarker) + k + len("-----")
			}
		} else {
			m.Block = strings.TrimSpace(line[:i]) == "" && strings.TrimSpace(line[headerEnd:]) == ""
		}
		return m, true
	}
	return Match{}, false
}

// IsKeyEnd reports whether line ends a private key block.
func IsKeyEnd(line string) bool {
	return strings.Contains(line, endMarker) && strings.Contains(line, "PRIVATE KEY")
}

// KeyBody reports whether line has the shape of a line inside a private key
// block: base64 alone on its line. Full is set for a line as wide as PEM (64)
// and OpenSSH (70) wrap theirs, without padding and with a character outside
// hex, so that a hex digest is not taken for one.
func KeyBody(line string) (body, full bool) {
	s := strings.TrimSpace(line)
	data := strings.TrimRight(s, "=")
	if data == "" || len(s)-len(data) > 2 {
		return false, false
	}
	hex := true
	for _, c := range []byte(data) {
		switch {
		case c >= '0' && c <= '9', c >= 'a' && c <= 'f':
		case c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z', c == '+', c == '/':
			hex = false
		default:
			return false, false
		}
	}
	return true, !hex && len(s) == len(data) && (len(s) == 64 || len(s) == 70)
}

// Placeholder is what stands for a credential in a masked line.
func Placeholder(detector string) string { return "[redacted " + detector + "]" }

// Redact replaces the matches of line, as Find returned them, by their
// placeholders.
func Redact(line string, ms []Match) string {
	var b strings.Builder
	at := 0
	for _, m := range ms {
		b.WriteString(line[at:m.Start])
		b.WriteString(Placeholder(m.Detector))
		at = m.End
	}
	b.WriteString(line[at:])
	return b.String()
}
