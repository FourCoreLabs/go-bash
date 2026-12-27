package od_test

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/FourCoreLabs/go-bash/builtins/od"
	"github.com/FourCoreLabs/go-bash/command"
)

func run(t *testing.T, stdin string, args ...string) (string, string, int) {
	t.Helper()
	var o, e bytes.Buffer
	res := od.New().Execute(context.Background(), append([]string{"od"}, args...), &command.Context{
		Cwd: "/", Stdin: strings.NewReader(stdin), Stdout: &o, Stderr: &e,
	})
	return o.String(), e.String(), res.ExitCode
}

func TestOdHex(t *testing.T) {
	out, _, _ := run(t, "ABC", "-A", "x", "-t", "x1")
	if !strings.Contains(out, "41 42 43") {
		t.Errorf("got %q", out)
	}
}

func TestOdDec(t *testing.T) {
	out, _, _ := run(t, "AB", "-A", "d", "-t", "d1")
	if !strings.Contains(out, "65") || !strings.Contains(out, "66") {
		t.Errorf("got %q", out)
	}
}

func TestOdChar(t *testing.T) {
	out, _, _ := run(t, "a", "-A", "n", "-t", "c")
	if !strings.Contains(out, " a") {
		t.Errorf("got %q", out)
	}
}

func TestOdHelp(t *testing.T) {
	out, _, code := run(t, "", "--help")
	if code != 0 || !strings.Contains(out, "Usage: od") {
		t.Errorf("help: %q code=%d", out, code)
	}
}

func TestOdUnknown(t *testing.T) {
	_, e, code := run(t, "", "--bogus")
	if code != 2 || !strings.Contains(e, "usage:") {
		t.Errorf("got code=%d e=%q", code, e)
	}
}

// The expected text is that of GNU od 8.32.
func TestOdLikeGNU(t *testing.T) {
	for _, c := range []struct{ in, args, want string }{
		{"\x01\x02\x03\x04\x05\x06\x07\x08", "-An -tu4 -j4 -N4", "  134678021\n"},
		{"\x01\x02\x03\x04", "-An -tx1", " 01 02 03 04\n"},
		{"AB\n", "-A x -t x1z -N 768", "000000 41 42 0a                                         >AB.<\n000003\n"},
		{"\xff\xff", "-Ad -td2", "0000000     -1\n0000002\n"},
	} {
		if out, e, code := run(t, c.in, strings.Fields(c.args)...); out != c.want || code != 0 {
			t.Errorf("%s: %q %q", c.args, out, e)
		}
	}
	// A type it does not know was once printed as octal without a word.
	if out, _, code := run(t, "AB", "-t", "q4"); code == 0 || out != "" {
		t.Errorf("unknown type: %q %d", out, code)
	}
}
