package grep_test

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/FourCoreLabs/go-bash/builtins/egrep"
	"github.com/FourCoreLabs/go-bash/command"
)

// TestBasicRegexEscapes pins how basic mode (plain grep) reads GNU BRE
// escapes and bare operators (DECISIONS.md, "grep basic mode").
func TestBasicRegexEscapes(t *testing.T) {
	cases := []struct {
		name  string
		stdin string
		files map[string]string
		args  []string
		want  string
		code  int
	}{
		// Escaped operators.
		{"alternation", "xa\nyb\nc\n", nil, []string{`a\|b`}, "xa\nyb\n", 0},
		{"group plus", "ab\nabab\naba\n(ab)+\n", nil, []string{"-x", `\(ab\)\+`}, "ab\nabab\n", 0},
		{"group plus -o", "xababy\n", nil, []string{"-o", `\(ab\)\+`}, "abab\n", 0},
		{"interval n,m", "x\nxx\nxxx\nxxxx\nx{2,3}\n", nil, []string{"-x", `x\{2,3\}`}, "xx\nxxx\n", 0},
		{"interval n", "x\nxx\nxxx\n", nil, []string{"-x", `x\{2\}`}, "xx\n", 0},
		{"interval n,", "x\nxx\nxxx\n", nil, []string{"-x", `x\{2,\}`}, "xx\nxxx\n", 0},
		{"interval ,m", "\nx\nxx\nxxx\n", nil, []string{"-x", `x\{,2\}`}, "\nx\nxx\n", 0},
		{"optional", "b\nab\naab\na?b\n", nil, []string{"-x", `a\?b`}, "b\nab\n", 0},

		// Brackets are copied verbatim. RE2 reads `\|` inside them as an
		// escaped `|`, so `[\|]` matches `|` but not `\` (GNU: both).
		{"bracket", "a|b\na\\b\nab\n", nil, []string{`a[\|]b`}, "a|b\n", 0},
		{"bracket leading ]", "a]b\na|b\nab\n", nil, []string{`a[]|]b`}, "a]b\na|b\n", 0},
		{"bracket class", "a1\nab\n", nil, []string{`a[[:digit:]\|]`}, "a1\n", 0},

		// Escaped backslash: `\\` is a literal backslash and the `|`
		// after it is bare (alternation here), not `\|`.
		{"literal backslash", "a\\b\naxb\n", nil, []string{`a\\b`}, "a\\b\n", 0},
		{"backslash then bare bar", "a\\x\nzb\nc\na|b\n", nil, []string{`a\\|b`}, "a\\x\nzb\na|b\n", 0},
		{"escaped dot", "a.b\naxb\n", nil, []string{`a\.b`}, "a.b\n", 0},

		// Nothing to repeat: the operator stays literal.
		{"leading plus", "+1\n1\n", nil, []string{`\+1`}, "+1\n", 0},
		{"anchored leading plus", "+1\n1+\n", nil, []string{`^\+`}, "+1\n", 0},
		{"malformed interval", "a{x\nax\n", nil, []string{`a\{x`}, "a{x\n", 0},

		// Bare operators match under both readings.
		{"bare alternation", "a\nb\nc\n", nil, []string{"a|b"}, "a\nb\n", 0},
		{"bare group plus", "ab\nabab\n(ab)+\n", nil, []string{"-x", "(ab)+"}, "ab\nabab\n(ab)+\n", 0},
		{"bare parens are text too", "exec(cmd)\nexeccmd\nexec\n", nil, []string{"exec(cmd)"}, "exec(cmd)\nexeccmd\n", 0},
		{"unbalanced paren is text", "Invoke(x)\nInvoke\n", nil, []string{"Invoke("}, "Invoke(x)\n", 0},
		{"table border", "| a |\nb | c\n", nil, []string{"^|"}, "| a |\n", 0},
		{"spaced bar", "a | b\na b\na|b\n", nil, []string{" | "}, "a | b\n", 0},
		{"table cell", "| web1 | 3 |\n| web2 | 1 |\n", nil, []string{"| web1 |"}, "| web1 | 3 |\n", 0},
		{"word anchors", "a cat sat\nconcat\n", nil, []string{`\<cat\>`}, "a cat sat\n", 0},
		{"word anchors -E", "a cat sat\nconcat\n", nil, []string{"-E", `\<cat\>`}, "a cat sat\n", 0},

		// -w and \K print only what they keep.
		{"-ow", "a b a\nab\n", nil, []string{"-ow", "[ab]"}, "a\nb\na\n", 0},
		{"-oP keep", "ip=10.0.0.5 ip=10.0.0.6\n", nil, []string{"-oP", `ip=\K[0-9.]+`}, "10.0.0.5\n10.0.0.6\n", 0},
		{"lookbehind is refused", "a\n", nil, []string{"-oP", `(?<=a)b`}, "", 2},

		// Glued values and -m.
		{"-m1", "a1\nb\na2\n", nil, []string{"-m1", "a"}, "a1\n", 0},
		{"-m keeps context", "a1\nb\na2\nc\n", nil, []string{"-m1", "-A2", "a"}, "a1\nb\na2\n", 0},
		{"-vxFf", "a\nb\nab\n", map[string]string{"/p": "a\n"}, []string{"-vxFf", "/p"}, "b\nab\n", 0},

		// Other modes are untouched.
		{"-E bare", "a\nb\nc\n", nil, []string{"-E", "a|b"}, "a\nb\n", 0},
		{"-E escaped is literal", "a\nb\na|b\n", nil, []string{"-E", `a\|b`}, "a|b\n", 0},
		{"-F escaped is fixed", "a\nb\na|b\na\\|b\n", nil, []string{"-F", `a\|b`}, "a\\|b\n", 0},

		// Every way a basic pattern reaches the matcher.
		{"-e", "foo\nbar\nbaz\nqux\n", nil, []string{"-e", `foo\|bar`, "-e", "baz"}, "foo\nbar\nbaz\n", 0},
		{"-f", "foo\nbar\nbaz\n", map[string]string{"/pats": "foo\\|bar\n"}, []string{"-f", "/pats"}, "foo\nbar\n", 0},
		{"-w", "foo\nfoobar\nbar baz\n", nil, []string{"-w", `foo\|bar`}, "foo\nbar baz\n", 0},
		{"-x", "foo\nfoox\nbar\n", nil, []string{"-x", `foo\|bar`}, "foo\nbar\n", 0},
		{"-i", "foo\nBar\nbaz\n", nil, []string{"-i", `FOO\|BAR`}, "foo\nBar\n", 0},
		{"-G after -E", "a\nb\na|b\n", nil, []string{"-E", "-G", `a\|b`}, "a\nb\na|b\n", 0},

		// No match still exits 1.
		{"no match", "c\n", nil, []string{`a\|b`}, "", 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out, errOut, code := runWith(t, tc.stdin, tc.files, tc.args...)
			if out != tc.want || code != tc.code {
				t.Errorf("grep %q: out=%q code=%d stderr=%q; want out=%q code=%d",
					tc.args, out, code, errOut, tc.want, tc.code)
			}
		})
	}
}

func TestTextFlagIsNoOp(t *testing.T) {
	for _, args := range [][]string{
		{"-a", "foo"},
		{"--text", "foo"},
		{"-an", "foo"},
		{"-na", "foo"},
	} {
		out, errOut, code := run(t, "bar\nfoo\n", args...)
		want := "foo\n"
		if strings.Contains(strings.Join(args, ""), "n") {
			want = "2:foo\n"
		}
		if code != 0 || out != want {
			t.Errorf("grep %q: out=%q code=%d stderr=%q; want %q", args, out, code, errOut, want)
		}
	}
	// An unknown letter in a cluster is still a usage error.
	if _, _, code := run(t, "foo\n", "-aZ", "foo"); code != 2 {
		t.Errorf("grep -aZ: code=%d, want 2", code)
	}
}

func TestEgrepBasicFlag(t *testing.T) {
	var o, e bytes.Buffer
	res := egrep.New().Execute(context.Background(),
		[]string{"egrep", "-G", `a\|b`},
		&command.Context{Cwd: "/", Stdin: strings.NewReader("a\nb\nc\n"), Stdout: &o, Stderr: &e})
	if res.ExitCode != 0 || o.String() != "a\nb\n" {
		t.Errorf("egrep -G: out=%q exit=%d stderr=%q", o.String(), res.ExitCode, e.String())
	}
}
