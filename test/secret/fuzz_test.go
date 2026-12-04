package secret_test

import (
	"strings"
	"testing"
	"time"

	"github.com/scoutbin/review/internal/secret"
)

func FuzzFind(f *testing.F) {
	for _, s := range []string{
		"AKIA" + cyc(b32, 16),
		"x ghp_" + cyc(alnum, 36) + " y",
		"sk-proj-" + cyc(urlsafe, 30) + "T3Blb" + "kFJ" + cyc(urlsafe, 30),
		"AccountKey=" + cyc(b64, 86) + "==",
		"SG." + cyc(urlsafe, 22) + "." + cyc(urlsafe, 43),
		"-----BEGIN " + "RSA PRIVATE KEY-----",
		`k="-----BEGIN ` + `PRIVATE KEY-----\nMIIE\n-----END ` + `PRIVATE KEY-----\n"`,
		"xapp-1-A0123456789-1234567890123-" + cyc(lowerNum, 64),
		"sk-sk-sk-sk-", "-----BEGIN -----BEGIN ",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, line string) {
		ms := secret.Find(line)
		at := 0
		for _, m := range ms {
			if m.Start < at || m.End <= m.Start || m.End > len(line) {
				t.Fatalf("bad span %+v in %q after %d", m, line, at)
			}
			at = m.End
		}
		out := secret.Redact(line, ms)
		for _, m := range ms {
			if m.Detector != secret.PrivateKey && strings.Contains(out, line[m.Start:m.End]) {
				t.Fatalf("credential %q is still in %q", line[m.Start:m.End], out)
			}
		}
		if len(ms) == 0 && out != line {
			t.Fatalf("Redact changed a line with no match: %q", line)
		}
	})
}

// TestAdversarialInputIsLinear scans 64 MiB lines made of the starts of every
// detector and logs how long each takes. It asserts no time, the run only has
// to end.
func TestAdversarialInputIsLinear(t *testing.T) {
	if testing.Short() {
		t.Skip("scans 64 MiB per input")
	}
	const size = 64 << 20
	units := []string{
		"sk-", "sk-ant-", "AKIA", "ghp_", "github_pat_", "xoxb-1", "SG.", "AccountKey=", "-----BEGIN ", "pypi-AgEIcHlwaS5vcmc",
		"sk-proj-T3Blb", "a", "-", "\x00", strings.Repeat("A", 100), "AKIA" + cyc(b32, 15) + " ",
	}
	for _, unit := range units {
		line := strings.Repeat(unit, size/len(unit)+1)[:size]
		start := time.Now()
		n := len(secret.Find(line))
		t.Logf("%q: %v, %d matches", unit[:min(len(unit), 24)], time.Since(start).Round(time.Millisecond), n)
	}
}
