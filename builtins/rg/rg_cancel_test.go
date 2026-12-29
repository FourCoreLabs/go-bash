package rg_test

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/FourCoreLabs/go-bash/builtins/rg"
	"github.com/FourCoreLabs/go-bash/command"
	"github.com/FourCoreLabs/go-bash/internal/builtinutil"
	"github.com/FourCoreLabs/go-bash/internal/cancelfs"
)

// As in grep, a caller's time limit has to end a search of a large tree.
func TestCancelStopsTheSearch(t *testing.T) {
	for _, at := range []string{"read", "list"} {
		t.Run(at, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			fs := cancelfs.New(t, 500, at, cancel)
			var o, e bytes.Buffer
			res := rg.New().Execute(ctx, []string{"rg", "x", "/tree"}, &command.Context{
				FS: fs, Cwd: "/", Stdin: strings.NewReader(""), Stdout: &o, Stderr: &e,
			})
			if fs.Reads > builtinutil.AtOnce() || at == "list" && (fs.Lists > 2 || fs.Reads > 0) {
				t.Errorf("went on after the cancellation: %d files read, %d folders listed", fs.Reads, fs.Lists)
			}
			if res.ExitCode != 2 {
				t.Errorf("exit code %d, want 2: the search was not complete", res.ExitCode)
			}
			if want := "rg: context canceled\n"; e.String() != want {
				t.Errorf("stderr %q, want %q once", e.String(), want)
			}
		})
	}
}
