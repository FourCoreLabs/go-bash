package strings_test

import (
	"bytes"
	"context"
	stdstrings "strings"
	"testing"

	"github.com/FourCoreLabs/go-bash/builtins/strings"
	"github.com/FourCoreLabs/go-bash/command"
	"github.com/FourCoreLabs/go-bash/fs/memfs"
)

func run(t *testing.T, mfs *memfs.FS, stdin string, args ...string) (string, string, int) {
	t.Helper()
	var o, e bytes.Buffer
	res := strings.New().Execute(context.Background(), append([]string{"strings"}, args...), &command.Context{
		FS: mfs, Cwd: "/", Stdin: stdstrings.NewReader(stdin), Stdout: &o, Stderr: &e,
	})
	return o.String(), e.String(), res.ExitCode
}

func TestStringsRuns(t *testing.T) {
	mfs := memfs.New()
	_ = mfs.WriteFile("/bin", []byte("abcd\x00\x01XYZW\x00short\x00"), 0o644)
	out, _, _ := run(t, mfs, "", "/bin")
	if !stdstrings.Contains(out, "abcd") || !stdstrings.Contains(out, "XYZW") || !stdstrings.Contains(out, "short") {
		t.Errorf("got %q", out)
	}
}

func TestStringsMinLen(t *testing.T) {
	mfs := memfs.New()
	_ = mfs.WriteFile("/bin", []byte("ab\x00abcdef"), 0o644)
	out, _, _ := run(t, mfs, "", "-n", "4", "/bin")
	if stdstrings.Contains(out, "ab\n") || !stdstrings.Contains(out, "abcdef") {
		t.Errorf("got %q", out)
	}
}

func TestStringsOffsetD(t *testing.T) {
	mfs := memfs.New()
	_ = mfs.WriteFile("/bin", []byte("\x00\x00abcd"), 0o644)
	out, _, _ := run(t, mfs, "", "-t", "d", "/bin")
	if !stdstrings.Contains(out, "abcd") || !stdstrings.Contains(out, "2") {
		t.Errorf("got %q", out)
	}
}

func TestStringsHelp(t *testing.T) {
	mfs := memfs.New()
	out, _, code := run(t, mfs, "", "--help")
	if code != 0 || !stdstrings.Contains(out, "Usage: strings") {
		t.Errorf("help: %q code=%d", out, code)
	}
}

func TestStringsUnknown(t *testing.T) {
	mfs := memfs.New()
	_, e, code := run(t, mfs, "", "--bogus")
	if code != 2 || !stdstrings.Contains(e, "usage:") {
		t.Errorf("got code=%d e=%q", code, e)
	}
}

func TestStringsEncoding(t *testing.T) {
	mfs := memfs.New()
	// One text at an even offset and one at an odd one, as in real programs.
	_ = mfs.WriteFile("/bin", []byte("narrow\x01\x00W\x00i\x00d\x00e\x00\x00\x00\x01O\x00d\x00d\x00s\x00\x00\x00\x00B\x00i\x00g\x00s\xff"), 0o644)
	for _, x := range []struct{ args, want string }{
		{"-e l", "Wide\nOdds\n"}, {"-el", "Wide\nOdds\n"}, {"--encoding=l -t d", "      8 Wide\n     19 Odds\n"},
		{"-e s", "narrow\n"}, {"-n 3 -e l", "Wide\nOdds\n"},
	} {
		out, stderr, code := run(t, mfs, "", append(stdstrings.Fields(x.args), "/bin")...)
		if code != 0 || !stdstrings.HasPrefix(out, x.want) {
			t.Errorf("%s: %q %q (%d), want %q", x.args, out, stderr, code, x.want)
		}
	}
	if out, _, _ := run(t, mfs, "", "-e", "b", "/bin"); !stdstrings.Contains(out, "Bigs") {
		t.Errorf("-e b: %q", out)
	}
	if _, stderr, code := run(t, mfs, "", "-e", "x", "/bin"); code == 0 || !stdstrings.Contains(stderr, "encoding") {
		t.Errorf("-e x: %q (%d)", stderr, code)
	}
}
