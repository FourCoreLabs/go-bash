package xxd_test

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/FourCoreLabs/go-bash/builtins/xxd"
	"github.com/FourCoreLabs/go-bash/command"
)

func run(stdin string, args ...string) (string, int) {
	var o, e bytes.Buffer
	res := xxd.New().Execute(context.Background(), append([]string{"xxd"}, args...), &command.Context{Cwd: "/", Stdin: strings.NewReader(stdin), Stdout: &o, Stderr: &e})
	return o.String(), res.ExitCode
}

func TestXxd(t *testing.T) {
	for _, c := range []struct{ in, args, want string }{
		{"Hello, world\n", "", "00000000: 4865 6c6c 6f2c 2077 6f72 6c64 0a         Hello, world.\n"},
		{"Hello", "-p", "48656c6c6f\n"},
		{"Hello", "-s 1 -l 2 -g 1 -c 4", "00000001: 65 6c        el\n"},
		{"48656c 6c6f\n", "-r -p", "Hello"},
		{"00000002: 4142  : 43 AB\n", "-r", "\x00\x00AB"},
	} {
		if out, code := run(c.in, strings.Fields(c.args)...); out != c.want || code != 0 {
			t.Errorf("%s: %q", c.args, out)
		}
	}
	all := make([]byte, 256)
	for i := range all {
		all[i] = byte(i)
	}
	dump, _ := run(string(all))
	if back, _ := run(dump, "-r"); back != string(all) {
		t.Errorf("there and back: %q", back)
	}
}
