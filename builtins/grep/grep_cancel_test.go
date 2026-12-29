package grep_test

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/FourCoreLabs/go-bash/builtins/egrep"
	"github.com/FourCoreLabs/go-bash/builtins/fgrep"
	"github.com/FourCoreLabs/go-bash/builtins/grep"
	"github.com/FourCoreLabs/go-bash/command"
	"github.com/FourCoreLabs/go-bash/internal/builtinutil"
	"github.com/FourCoreLabs/go-bash/internal/cancelfs"
)

// A caller's time limit has to end a search of a large tree. It used to run
// to the end of the tree, long after the limit.
func TestCancelStopsTheSearch(t *testing.T) {
	for _, cmd := range []command.Command{grep.New(), egrep.New(), fgrep.New()} {
		for _, at := range []string{"read", "list"} {
			t.Run(string(cmd.Name())+" "+at, func(t *testing.T) {
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				fs := cancelfs.New(t, 500, at, cancel)
				var o, e bytes.Buffer
				res := cmd.Execute(ctx, []string{string(cmd.Name()), "-r", "x", "/tree"}, &command.Context{
					FS: fs, Cwd: "/", Stdin: strings.NewReader(""), Stdout: &o, Stderr: &e,
				})
				if fs.Reads > builtinutil.AtOnce() || at == "list" && (fs.Lists > 2 || fs.Reads > 0) {
					t.Errorf("went on after the cancellation: %d files read, %d folders listed", fs.Reads, fs.Lists)
				}
				if res.ExitCode != 2 {
					t.Errorf("exit code %d, want 2: the search was not complete", res.ExitCode)
				}
				if want := "grep: context canceled\n"; e.String() != want {
					t.Errorf("stderr %q, want %q once", e.String(), want)
				}
			})
		}
	}
}

// One large file is left as well, not only the walk between files.
func TestCancelStopsInsideAFile(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var in strings.Builder
	for i := range 5000 {
		fmt.Fprintf(&in, "x%d\n", i)
	}
	var o, e bytes.Buffer
	res := grep.New().Execute(ctx, []string{"grep", "-c", "x"}, &command.Context{
		Cwd: "/", Stdin: strings.NewReader(in.String()), Stdout: &o, Stderr: &e,
	})
	if res.ExitCode != 2 || o.String() != "" {
		t.Errorf("code %d, stdout %q: a count of a part must not look like the whole", res.ExitCode, o.String())
	}
}
