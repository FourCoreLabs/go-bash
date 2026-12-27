// Package strings implements the `strings` built-in.
//
// Flags: -n MIN (default 4), -a (all sections — no-op since we have
// no sections), -t {d,o,x} print offset prefix, -e {s,S,l,b} the encoding.
package strings

import (
	"context"
	"fmt"
	"io"
	stdstrings "strings"

	"github.com/FourCoreLabs/go-bash/command"
	"github.com/FourCoreLabs/go-bash/internal/builtinutil"
)

const usage = "strings [-a] [-n MIN] [-t d|o|x] [-e s|S|l|b] [FILE...]"
const helpText = `Usage: strings [OPTION]... [FILE]...
Print printable character sequences of at least MIN length in each FILE.

  -a, --all          scan whole file (default)
  -n, --bytes=MIN    minimum sequence length (default 4)
  -t, --radix=FMT    write each string preceded by its byte offset (d, o, x)
  -e, --encoding=E   s: 7-bit (default), S: 8-bit, l: UTF-16 little-endian, as in Windows programs, b: big-endian`

// New returns the strings command.
func New() command.Command { return command.Define("strings", run) }

func run(_ context.Context, args []string, c *command.Context) command.Result {
	minLen := 4
	radix, encoding := "", "s"
	var files []string
	i := 1
	for ; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--help":
			builtinutil.PrintHelp(c.Stdout, helpText)
			return command.Result{ExitCode: 0}
		case a == "-a", a == "--all":
			// no-op
		case a == "-n", a == "--bytes":
			if i+1 >= len(args) {
				return builtinutil.UsageError(c.Stderr, usage)
			}
			i++
			n := 0
			if _, err := fmt.Sscanf(args[i], "%d", &n); err != nil || n < 1 {
				return builtinutil.Errorf(c.Stderr, "strings", 1, "invalid -n")
			}
			minLen = n
		case stdstrings.HasPrefix(a, "--bytes="):
			n := 0
			if _, err := fmt.Sscanf(stdstrings.TrimPrefix(a, "--bytes="), "%d", &n); err != nil || n < 1 {
				return builtinutil.Errorf(c.Stderr, "strings", 1, "invalid -n")
			}
			minLen = n
		case stdstrings.HasPrefix(a, "-n") && len(a) > 2:
			n := 0
			if _, err := fmt.Sscanf(a[2:], "%d", &n); err != nil || n < 1 {
				return builtinutil.Errorf(c.Stderr, "strings", 1, "invalid -n")
			}
			minLen = n
		case a == "-t", a == "--radix":
			if i+1 >= len(args) {
				return builtinutil.UsageError(c.Stderr, usage)
			}
			i++
			radix = args[i]
		case stdstrings.HasPrefix(a, "--radix="):
			radix = stdstrings.TrimPrefix(a, "--radix=")
		case stdstrings.HasPrefix(a, "-t") && len(a) > 2:
			radix = a[2:]
		case a == "-e", a == "--encoding":
			if i+1 >= len(args) {
				return builtinutil.UsageError(c.Stderr, usage)
			}
			i++
			encoding = args[i]
		case stdstrings.HasPrefix(a, "--encoding="):
			encoding = stdstrings.TrimPrefix(a, "--encoding=")
		case stdstrings.HasPrefix(a, "-e") && len(a) > 2:
			encoding = a[2:]
		case a == "--":
			i++
			files = append(files, args[i:]...)
			goto run
		case stdstrings.HasPrefix(a, "-") && len(a) > 1 && a != "-":
			return builtinutil.UsageError(c.Stderr, usage)
		default:
			files = append(files, a)
		}
	}
run:
	if len(encoding) != 1 || !stdstrings.Contains("sSlb", encoding) {
		return builtinutil.Errorf(c.Stderr, "strings", 1, "encoding %q: use s, S, l or b", encoding)
	}
	if len(files) == 0 {
		files = []string{"-"}
	}
	exit := 0
	for _, f := range files {
		r, closer, err := builtinutil.OpenInput(c, f)
		if err != nil {
			_, _ = fmt.Fprintf(c.Stderr, "strings: %s: %v\n", f, err)
			exit = 1
			continue
		}
		data, err := io.ReadAll(r)
		if closer != nil {
			_ = closer.Close()
		}
		if err != nil {
			_, _ = fmt.Fprintf(c.Stderr, "strings: %s: %v\n", f, err)
			exit = 1
			continue
		}
		emit(c.Stdout, data, minLen, radix, encoding[0])
	}
	return command.Result{ExitCode: exit}
}

func emit(w io.Writer, data []byte, minLen int, radix string, encoding byte) {
	width := 1 // bytes in a character
	if encoding == 'l' || encoding == 'b' {
		width = 2
	}
	// char is the printable character at i, or 0.
	char := func(i int) byte {
		if i+width > len(data) {
			return 0
		}
		b, zero := data[i], byte(0)
		switch encoding {
		case 'l':
			zero = data[i+1]
		case 'b':
			zero, b = data[i], data[i+1]
		case 'S':
			if b >= 0x80 {
				return b
			}
		}
		if zero != 0 || !isPrintable(b) {
			return 0
		}
		return b
	}
	var run []byte
	for i := 0; i < len(data); {
		run = run[:0]
		end := i
		for ch := char(end); ch != 0; ch = char(end) {
			run = append(run, ch)
			end += width
		}
		if len(run) >= minLen {
			writeRun(w, run, i, radix)
			i = end
		} else if i++; width == 1 && end > i {
			i = end
		}
	}
}

func writeRun(w io.Writer, run []byte, off int, radix string) {
	switch radix {
	case "d":
		_, _ = fmt.Fprintf(w, "%7d %s\n", off, run)
	case "o":
		_, _ = fmt.Fprintf(w, "%7o %s\n", off, run)
	case "x":
		_, _ = fmt.Fprintf(w, "%7x %s\n", off, run)
	default:
		_, _ = fmt.Fprintf(w, "%s\n", run)
	}
}

func isPrintable(b byte) bool {
	return (b >= 0x20 && b < 0x7f) || b == '\t'
}

func init() { command.RegisterBuiltin(New()) }
