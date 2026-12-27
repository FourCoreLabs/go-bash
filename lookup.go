package gobash

import (
	"context"
	"fmt"
	"io"

	"github.com/FourCoreLabs/sh/interp"
	"github.com/FourCoreLabs/sh/syntax"
)

// lookup answers "command -v", "command -V" and "type" when they ask for a
// command of the registry. The interpreter's own search looks for files on
// PATH, where registered commands are not, so it called them missing. ok is
// false when the interpreter's answer stands.
func (b *Bash) lookup(ctx context.Context, args []string, isFunc func(string) bool) (found, ok bool) {
	if isFunc(args[0]) {
		return false, false // the script has its own
	}
	names, mode := args[1:], ""
	if len(names) > 0 && len(names[0]) == 2 && names[0][0] == '-' && names[0] != "--" {
		mode, names = names[0], names[1:]
	}
	command := args[0] == "command"
	switch {
	case command && (mode == "-v" || mode == "-V"):
	case args[0] == "type" && (mode == "" || mode == "-t" || mode == "-p" || mode == "-P"):
	default:
		return false, false
	}
	own := func(name string) bool { return isFunc(name) || syntax.IsKeyword(name) || interp.IsBuiltin(name) }
	registered := false
	for _, name := range names {
		if _, has := b.registry.Lookup(name); has && !own(name) {
			registered = true
		}
	}
	if !registered {
		return false, false
	}
	hc := interp.HandlerCtx(ctx)
	hits := 0
	for _, name := range names {
		kind, long, short := "", "", name
		_, has := b.registry.Find(name)
		switch {
		case isFunc(name):
			kind, long = "function", " is a function"
		case syntax.IsKeyword(name):
			kind, long = "keyword", " is a shell keyword"
		case interp.IsBuiltin(name):
			kind, long = "builtin", " is a shell builtin"
		case has:
			kind, short = "file", "/usr/bin/"+name
			long = " is " + short
		default:
			if mode == "" || mode == "-V" {
				_, _ = fmt.Fprintf(hc.Stderr, "%s: %s: not found\n", args[0], name)
			}
			continue
		}
		hits++
		switch mode {
		case "-t":
			_, _ = io.WriteString(hc.Stdout, kind+"\n")
		case "-v":
			_, _ = io.WriteString(hc.Stdout, short+"\n")
		case "-p", "-P":
			if kind == "file" {
				_, _ = io.WriteString(hc.Stdout, short+"\n")
			}
		default:
			_, _ = io.WriteString(hc.Stdout, name+long+"\n")
		}
	}
	// As in bash: "command" needs one of the names, "type" needs them all.
	return hits == len(names) || command && hits > 0, true
}
