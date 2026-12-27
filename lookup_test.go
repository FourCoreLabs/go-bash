package gobash_test

import (
	"context"
	"testing"

	gobash "github.com/FourCoreLabs/go-bash"
	"github.com/FourCoreLabs/go-bash/command"
	"github.com/FourCoreLabs/go-bash/fs/memfs"
)

// A command a script can run is one the script can look up.
func TestRegisteredCommandsAreFound(t *testing.T) {
	b, err := gobash.New(gobash.BashOptions{FS: memfs.New()})
	if err != nil {
		t.Fatal(err)
	}
	b.Registry().Register(command.Define("python", func(context.Context, []string, *command.Context) command.Result {
		return command.Result{Stdout: "ran\n"}
	}))
	b.Registry().Register(command.Placeholder(command.Define("ruby", func(context.Context, []string, *command.Context) command.Result {
		return command.Result{Stdout: "no ruby here\n", ExitCode: 127}
	})))
	for script, want := range map[string]string{
		"command -v python":                                            "/usr/bin/python\n",
		"$(command -v python)":                                         "ran\n",
		"which python nothere; echo $?":                                "/usr/bin/python\n1\n",
		"type python":                                                  "python is /usr/bin/python\n",
		"type -t python if echo":                                       "file\nkeyword\nbuiltin\n",
		"f() { :; }; type -t f python":                                 "function\nfile\n",
		"command -v nothere python; echo $?":                           "/usr/bin/python\n0\n",
		"type nothere python 2>/dev/null; echo $?":                     "python is /usr/bin/python\n1\n",
		"ruby; echo $?":                                                "no ruby here\n127\n",
		"command -v ruby; which ruby; echo $?":                         "1\n",
		"type ruby 2>/dev/null; type -t ruby; echo $?":                 "1\n",
		"command() { echo own $2; }; command -v python":                "own python\n",
		"command -v nothere; echo $?":                                  "1\n",
		"if command -v python >/dev/null 2>&1; then echo yes; fi":      "yes\n",
		"python() { echo mine; }; command -v python; command python x": "python\nran\n",
	} {
		got, err := b.Exec(context.Background(), script, gobash.ExecOptions{RawScript: true})
		if err != nil || got.Stdout != want {
			t.Errorf("%s\n = %q %q %v, want %q", script, got.Stdout, got.Stderr, err, want)
		}
	}
}
