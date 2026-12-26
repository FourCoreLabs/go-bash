package gobash_test

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	gobash "github.com/FourCoreLabs/go-bash"
	gbfs "github.com/FourCoreLabs/go-bash/fs"
)

// TestGNUIdioms runs one-liners an agent is likely to write and compares them
// with the output of real tools: GNU coreutils, grep, sed and findutils, gawk,
// jq 1.7 and ripgrep on Debian trixie with LC_ALL=C. Callers know these tools
// from their documentation, so a result that differs without an error is read
// as a fact about the data.
//
// The final newline is not compared.
func TestGNUIdioms(t *testing.T) {
	raw, err := os.ReadFile("testdata/gnu_idioms.json")
	if err != nil {
		t.Fatal(err)
	}
	var suite struct {
		Setup string
		Cases []struct {
			Script, Stdout string
			Exit           int
		}
	}
	if err := json.Unmarshal(raw, &suite); err != nil {
		t.Fatal(err)
	}
	normalize := func(s string) string { return strings.TrimRight(s, "\n") }
	for _, tc := range suite.Cases {
		t.Run(tc.Script, func(t *testing.T) {
			t.Parallel()
			b, err := gobash.New(gobash.BashOptions{
				Cwd:   "/tmp/w",
				Env:   map[string]string{"HOME": "/root"},
				Files: map[string]gbfs.FileInit{"/tmp/w/.keep": {}},
			})
			if err != nil {
				t.Fatal(err)
			}
			if r, err := b.Exec(context.Background(), suite.Setup, gobash.ExecOptions{}); err != nil || r.ExitCode != 0 {
				t.Fatalf("setup: %v %q", err, r.Stderr)
			}
			r, err := b.Exec(context.Background(), tc.Script, gobash.ExecOptions{})
			if err != nil {
				t.Fatal(err)
			}
			if normalize(r.Stdout) != normalize(tc.Stdout) || r.ExitCode != tc.Exit {
				t.Errorf("exit %d, stdout %q, stderr %q\nwant exit %d, stdout %q", r.ExitCode, r.Stdout, r.Stderr, tc.Exit, tc.Stdout)
			}
		})
	}
}
