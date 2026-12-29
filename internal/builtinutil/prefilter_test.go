package builtinutil

import (
	"regexp"
	"testing"
)

// The filter may let a line through that does not match, never the reverse.
func TestPrefilterNeverHidesAMatch(t *testing.T) {
	patterns := []string{
		`CryptProtectData|CryptUnprotectData|DPAPI|dpapi|[Kk]eyring`, `.{0,60}Token.{0,9}`, `(?i)token|kelvin`,
		`(?i)(?:stra` + "\u00df" + `e|x)`, `a*`, `(ab)*c`, `(ab)+`, `(?:ab){0,2}`, `(?:ab){2}`, `^$`, `\bfoo\b`, `foo|`, `(?i:foo)|Bar`,
		"\ufffd", "x\ufffd", `[[:upper:]]+=\d+`, `é|É`, `(?i)é`, `k|K`, `(?s)a.b`, `foo.*bar|baz`, `\Qa.b\E`, `(?i)s3`, `colou?r`,
	}
	lines := []string{
		"", "a", "c", "ababc", "abab", "x CryptProtectData(", "dpapi", "Keyring", "keyring", "OpenProcessToken(h)", "TOKEN", "to\u212Aen",
		"\u212Aelvin", "STRASSE", "stra\u00dfe", "\u017f3", "S3", "x\xff", "\xff", "\ufffd", "FOO", "foo", "Bar", "bar", "a foo bar", "baz", "A=1",
		"É", "é", "a.b", "axb", "color", "colour", "K",
	}
	for _, p := range patterns {
		re := regexp.MustCompile(p)
		may, file := Prefilter(re), PrefilterFile(re)
		for _, l := range lines {
			if re.MatchString(l) && !may(l) {
				t.Errorf("%q matches %q but the filter drops it", p, l)
			}
			if re.MatchString(l) && !file([]byte("one\n"+l+"\ntwo\n")) {
				t.Errorf("%q matches %q but its file is dropped", p, l)
			}
		}
	}
}

func TestPrefilterRulesOutLines(t *testing.T) {
	for _, p := range []string{`CryptProtectData|CryptUnprotectData|DPAPI|[Kk]eyring`, `.{0,60}Token.{0,9}`, `(?i)token|secret`, `\b(?:Token)\b`} {
		if Prefilter(regexp.MustCompile(p))("    v49 = *(uint64_u *)(uintptr_t)v43;") || PrefilterFile(regexp.MustCompile(p))([]byte("\xff\xfe\nv43;\n")) {
			t.Errorf("%q: a line without any of its words is not ruled out", p)
		}
	}
}
