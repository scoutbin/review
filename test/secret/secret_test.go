package secret_test

import (
	"strings"
	"testing"

	"github.com/scoutbin/review/internal/secret"
)

// Test credentials are built at run time from a prefix and a cycle of the
// charset, so no credential-shaped string is in this repository.
const (
	upper    = "ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	lower    = "abcdefghijklmnopqrstuvwxyz"
	digit    = "0123456789"
	alnum    = upper + lower + digit
	urlsafe  = alnum + "_-"
	b32      = upper + "234567"
	b64      = alnum + "+/"
	lowerHex = "abcdef" + digit
	lowerNum = lower + digit
)

// cyc is n bytes of alphabet, repeated as needed.
func cyc(alphabet string, n int) string {
	return strings.Repeat(alphabet, n/len(alphabet)+1)[:n]
}

func TestFindTable(t *testing.T) {
	testcases := []struct {
		name     string
		detector string
		hits     []string
		misses   []string
	}{
		{"aws access key id", "aws-access-key-id",
			[]string{"AKIA" + cyc(b32, 16), "ASIA" + cyc(b32, 16)},
			[]string{"AKIA" + cyc(b32, 15), "AKIA" + cyc(b32, 17), "AKIA" + "1" + cyc(b32, 15), "akia" + cyc(b32, 16),
				"AKIA" + "IOSFODNN7" + "EXAMPLE", "ASIA" + "IOSFODNN7" + "EXAMPLE", "X" + "AKIA" + cyc(b32, 16)}},
		{"github token", "github-token",
			[]string{"ghp_" + cyc(alnum, 36), "gho_" + cyc(alnum, 36), "ghu_" + cyc(alnum, 36), "ghs_" + cyc(alnum, 36), "ghr_" + cyc(alnum, 36)},
			[]string{"ghp_" + cyc(alnum, 35), "ghp_" + cyc(alnum, 37), "ghp_" + cyc(alnum, 20) + "-" + cyc(alnum, 15), "ghx_" + cyc(alnum, 36), "my" + "ghp_" + cyc(alnum, 36)}},
		{"github fine-grained token", "github-fine-grained-token",
			[]string{"github_pat_" + cyc(alnum+"_", 82)},
			[]string{"github_pat_" + cyc(alnum+"_", 81), "github_pat_" + cyc(alnum+"_", 83), "github_pat_" + cyc(alnum, 40) + "-" + cyc(alnum, 41)}},
		{"gitlab token", "gitlab-token",
			[]string{"glpat-" + cyc(urlsafe, 20)},
			[]string{"glpat-" + cyc(urlsafe, 19), "glpat-" + cyc(urlsafe, 21), "glpat-" + cyc(urlsafe, 10) + "." + cyc(urlsafe, 9)}},
		{"slack token", "slack-token",
			[]string{"xoxb-1234567890-1234567890123-" + cyc(alnum, 24), "xoxp-" + cyc(alnum+"-", 72), "xoxa-" + cyc(alnum+"-", 40), "xoxr-" + cyc(alnum+"-", 100)},
			[]string{"xoxb-" + cyc(alnum+"-", 39), "xoxb-" + cyc(alnum+"-", 101), "xoxz-" + cyc(alnum+"-", 50), "xoxb-" + cyc(alnum, 20) + "_" + cyc(alnum, 19)}},
		{"slack app token", "slack-app-token",
			[]string{"xapp-1-A0123456789-1234567890123-" + cyc(lowerNum, 64)},
			[]string{"xapp-1-A0123456789-1234567890123-" + cyc(lowerNum, 63), "xapp-1-A0123456789-1234567890123-" + cyc(lowerNum, 65),
				"xapp-1-A0123456789-1234567890123-" + cyc(upper, 64), "xapp-2-A0123456789-1234567890123-" + cyc(lowerNum, 64)}},
		{"stripe live key", "stripe-live-key",
			[]string{"sk_live_" + cyc(alnum, 24), "rk_live_" + cyc(alnum, 99)},
			[]string{"sk_live_" + cyc(alnum, 23), "sk_live_" + cyc(alnum, 100), "sk_test_" + cyc(alnum, 24), "pk_live_" + cyc(alnum, 24)}},
		{"google api key", "google-api-key",
			[]string{"AIza" + cyc(urlsafe, 35)},
			[]string{"AIza" + cyc(urlsafe, 34), "AIza" + cyc(urlsafe, 36), "AIza" + cyc(urlsafe, 17) + "." + cyc(urlsafe, 17), "aiza" + cyc(urlsafe, 35)}},
		{"anthropic api key", "anthropic-api-key",
			[]string{"sk-ant-api03-" + cyc(urlsafe, 93), "sk-ant-admin01-" + cyc(urlsafe, 93)},
			[]string{"sk-ant-api03-" + cyc(urlsafe, 60), "sk-ant-api03-" + cyc(urlsafe, 120), "sk-ant-api03-" + cyc(urlsafe, 40) + "." + cyc(urlsafe, 40)}},
		{"openai api key", "openai-api-key",
			[]string{"sk-proj-" + cyc(urlsafe, 30) + "T3Blb" + "kFJ" + cyc(urlsafe, 30), "sk-" + cyc(alnum, 20) + "T3Blb" + "kFJ" + cyc(alnum, 20)},
			[]string{"sk-proj-" + cyc(urlsafe, 80), "sk-" + cyc(alnum, 48), "sk-" + cyc(alnum, 5) + "T3Blb" + "kFJ" + cyc(alnum, 5), "sk-proj-" + cyc(urlsafe, 120) + "T3Blb" + "kFJ" + cyc(urlsafe, 120)}},
		{"npm token", "npm-token",
			[]string{"npm_" + cyc(alnum, 36)},
			[]string{"npm_" + cyc(alnum, 35), "npm_" + cyc(alnum, 37), "npm_" + cyc(alnum, 18) + "-" + cyc(alnum, 17)}},
		{"pypi token", "pypi-token",
			[]string{"pypi-AgEIcHlwaS5vcmc" + cyc(urlsafe, 100)},
			[]string{"pypi-AgEIcHlwaS5vcmc" + cyc(urlsafe, 20), "pypi-AgEIcHlwaS5vcmd" + cyc(urlsafe, 100), "pypi-AgEIcHlwaS5vcmc" + cyc(urlsafe, 400)}},
		{"twilio api key", "twilio-api-key",
			[]string{"SK" + cyc(lowerHex, 32)},
			[]string{"SK" + cyc(lowerHex, 31), "SK" + cyc(lowerHex, 33), "SK" + cyc(upper[:6]+digit, 32), "sk" + cyc(lowerHex, 32), "DISK" + cyc(lowerHex, 32)}},
		{"sendgrid api key", "sendgrid-api-key",
			[]string{"SG." + cyc(urlsafe, 22) + "." + cyc(urlsafe, 43)},
			[]string{"SG." + cyc(urlsafe, 21) + "." + cyc(urlsafe, 43), "SG." + cyc(urlsafe, 22) + "." + cyc(urlsafe, 44), "SG." + cyc(urlsafe, 22) + "-" + cyc(urlsafe, 43)}},
		{"shopify token", "shopify-token",
			[]string{"shpat_" + cyc(lowerHex, 32), "shpca_" + cyc(lowerHex, 32), "shppa_" + cyc(lowerHex, 32), "shpss_" + cyc(lowerHex, 32)},
			[]string{"shpat_" + cyc(lowerHex, 31), "shpat_" + cyc(lowerHex, 33), "shpat_" + cyc(upper[:6]+digit, 32)}},
		{"azure storage key", "azure-storage-key",
			[]string{"AccountKey=" + cyc(b64, 86) + "=="},
			[]string{"AccountKey=" + cyc(b64, 85) + "==", "AccountKey=" + cyc(b64, 87) + "==", "AccountKey=" + cyc(b64, 86) + "=", "AccountKey=" + cyc(b64, 86), "StorageAccountKey=" + cyc(b64, 86) + "=="}},
		{"digitalocean token", "digitalocean-token",
			[]string{"dop_v1_" + cyc(lowerHex, 64)},
			[]string{"dop_v1_" + cyc(lowerHex, 63), "dop_v1_" + cyc(lowerHex, 65), "dop_v2_" + cyc(lowerHex, 64)}},
		{"private key header", secret.PrivateKey,
			[]string{"-----BEGIN " + "PRIVATE KEY-----", "-----BEGIN " + "RSA PRIVATE KEY-----", "-----BEGIN " + "EC PRIVATE KEY-----", "-----BEGIN " + "DSA PRIVATE KEY-----",
				"-----BEGIN " + "OPENSSH PRIVATE KEY-----", "-----BEGIN " + "ENCRYPTED PRIVATE KEY-----", "-----BEGIN " + "PGP PRIVATE KEY BLOCK-----"},
			[]string{"-----BEGIN " + "PUBLIC KEY-----", "-----BEGIN " + "CERTIFICATE-----", "-----BEGIN " + "PRIVATE KEY----", "BEGIN " + "PRIVATE KEY", "-----BEGIN " + "FOO PRIVATE KEY-----"}},
	}
	wrap := []struct{ before, after string }{{"", ""}, {`token = "`, `"`}, {"export X=", " # note"}, {`{"k":"`, `"}`}}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			for _, hit := range tc.hits {
				for _, w := range wrap {
					line := w.before + hit + w.after
					ms := secret.Find(line)
					if len(ms) != 1 || ms[0].Detector != tc.detector || line[ms[0].Start:ms[0].End] != hit && tc.detector != secret.PrivateKey {
						t.Errorf("Find(%q) = %+v, want one %s", line, ms, tc.detector)
						continue
					}
					if tc.detector != secret.PrivateKey && (ms[0].Size != len(hit) || !strings.HasPrefix(hit, ms[0].Prefix)) {
						t.Errorf("Find(%q) = %+v, want size %d and a prefix of the credential", line, ms[0], len(hit))
					}
				}
			}
			for _, miss := range tc.misses {
				for _, w := range wrap {
					if line := w.before + miss + w.after; len(secret.Find(line)) != 0 {
						t.Errorf("Find(%q) = %+v, want none", line, secret.Find(line))
					}
				}
			}
		})
	}
}

func TestFindSeveralAndRedact(t *testing.T) {
	aws := "AKIA" + cyc(b32, 16)
	gh := "ghp_" + cyc(alnum, 36)
	key := "-----BEGIN " + "RSA PRIVATE KEY-----"
	testcases := []struct {
		name  string
		line  string
		want  string
		block bool
	}{
		{"two credentials", "a=" + aws + " b=" + gh + " c", "a=[redacted aws-access-key-id] b=[redacted github-token] c", false},
		{"no credential", "plain text AKIA", "plain text AKIA", false},
		{"standalone private key header opens a block", "  " + key + "  ", "  [redacted private-key]", true},
		{"private key header with text before it is not a block", "key: " + key, "key: [redacted private-key]", false},
		{"private key on one line ends at its end marker", `"` + key + `\nMIIE\n-----END ` + `RSA PRIVATE KEY-----\n", x`, `"[redacted private-key]\n", x`, false},
		{"private key header inside code masks the rest of the line", `s := "` + key + `\n" + b`, `s := "[redacted private-key]`, false},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			ms := secret.Find(tc.line)
			got := secret.Redact(tc.line, ms)
			if got != tc.want {
				t.Errorf("Redact = %q, want %q", got, tc.want)
			}
			if block := len(ms) > 0 && ms[len(ms)-1].Block; block != tc.block {
				t.Errorf("Block = %v, want %v", block, tc.block)
			}
		})
	}
}

func TestIsKeyEnd(t *testing.T) {
	for line, want := range map[string]bool{
		"-----END " + "RSA PRIVATE KEY-----": true,
		"-----END " + "CERTIFICATE-----":     false,
		"MIIEvQIBADANBg":                     false,
	} {
		if got := secret.IsKeyEnd(line); got != want {
			t.Errorf("IsKeyEnd(%q) = %v, want %v", line, got, want)
		}
	}
}
