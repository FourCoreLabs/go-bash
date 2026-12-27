// Package xxd implements the `xxd` built-in: a hex dump, and back.
package xxd

import (
	"context"
	"encoding/hex"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/FourCoreLabs/go-bash/command"
	"github.com/FourCoreLabs/go-bash/internal/builtinutil"
)

const usage = "xxd [-p] [-u] [-s [-]OFFSET] [-l LENGTH] [-c COLS] [-g BYTES] [FILE] | xxd -r [-p] [FILE]"
const helpText = `Usage: xxd [OPTION]... [FILE]
Hex dump of FILE or stdin, or with -r the bytes of a hex dump, on stdout.

  -s OFFSET   start there; -OFFSET counts from the end
  -l LENGTH   stop after so many bytes
  -c COLS     bytes per line (default 16, with -p 30; -p -c 0 is one line)
  -g BYTES    bytes per group (default 2)
  -p          only the hex digits
  -u          upper case
  -r          back to bytes; with -p from plain digits`

// New returns the xxd command.
func New() command.Command { return command.Define("xxd", run) }

func run(_ context.Context, args []string, c *command.Context) command.Result {
	var plain, upper, back bool
	skip, length, cols, group := int64(0), int64(-1), int64(-1), int64(2)
	var files []string
	for i := 1; i < len(args); i++ {
		a := args[i]
		if a == "--help" || a == "-h" || a == "-help" {
			builtinutil.PrintHelp(c.Stdout, helpText)
			return command.Result{}
		}
		if len(a) < 2 || a[0] != '-' {
			files = append(files, a)
			continue
		}
		into := map[byte]*int64{'s': &skip, 'l': &length, 'c': &cols, 'g': &group}[a[1]]
		if into != nil && a != "-ps" {
			value := a[2:]
			if long := map[byte]string{'s': "-seek", 'l': "-len", 'c': "-cols", 'g': "-groupsize"}[a[1]]; a == long || value == "" {
				if i++; i == len(args) {
					return builtinutil.UsageError(c.Stderr, usage)
				}
				value = args[i]
			}
			n, err := strconv.ParseInt(strings.TrimPrefix(value, "+"), 0, 64)
			if err != nil || n < 0 && a[1] != 's' {
				return builtinutil.Errorf(c.Stderr, "xxd", 1, "invalid number '%s' for -%c", value, a[1])
			}
			*into = n
			continue
		}
		switch a {
		case "-ps", "-postscript", "-plain":
			plain = true
			continue
		case "-revert":
			back = true
			continue
		}
		for _, f := range a[1:] {
			switch f {
			case 'p':
				plain = true
			case 'u':
				upper = true
			case 'r':
				back = true
			default:
				return builtinutil.UsageError(c.Stderr, usage)
			}
		}
	}
	if len(files) > 1 {
		return builtinutil.Errorf(c.Stderr, "xxd", 1, "one file; write to another with >")
	}
	data, err := builtinutil.ReadAllInputs(c, files)
	if err != nil {
		return builtinutil.Errorf(c.Stderr, "xxd", 2, "%v", err)
	}
	if back {
		out := revert(string(data), plain)
		_, _ = c.Stdout.Write(out)
		return command.Result{}
	}
	if skip < 0 {
		skip = max(0, int64(len(data))+skip)
	}
	skip = min(skip, int64(len(data)))
	data = data[skip:]
	if length >= 0 && length < int64(len(data)) {
		data = data[:length]
	}
	switch {
	case cols < 0 && plain:
		cols = 30
	case cols < 0:
		cols = 16
	case cols == 0 && plain:
		cols = int64(max(1, len(data)))
	case cols == 0:
		cols = 16
	}
	if group == 0 || group > cols {
		group = cols
	}
	digits := hex.EncodeToString
	if upper {
		digits = func(b []byte) string { return strings.ToUpper(hex.EncodeToString(b)) }
	}
	for off := int64(0); off < int64(len(data)); off += cols {
		row := data[off:min(off+cols, int64(len(data)))]
		if plain {
			_, _ = io.WriteString(c.Stdout, digits(row)+"\n")
			continue
		}
		var line strings.Builder
		for i := int64(0); i < cols; i++ {
			if i < int64(len(row)) {
				line.WriteString(digits(row[i : i+1]))
			} else {
				line.WriteString("  ")
			}
			if (i+1)%group == 0 {
				line.WriteByte(' ')
			}
		}
		if cols%group != 0 {
			line.WriteByte(' ')
		}
		text := []byte(string(row))
		for i, b := range text {
			if b < 0x20 || b > 0x7e {
				text[i] = '.'
			}
		}
		_, _ = fmt.Fprintf(c.Stdout, "%08x: %s %s\n", skip+off, line.String(), text)
	}
	return command.Result{}
}

// revert reads plain digits, or lines of "offset: digits  text".
func revert(s string, plain bool) []byte {
	var out []byte
	for line := range strings.Lines(s) {
		if !plain {
			at, rest, ok := strings.Cut(line, ":")
			off, err := strconv.ParseUint(strings.TrimSpace(at), 16, 31)
			if !ok || err != nil {
				continue
			}
			for uint64(len(out)) < off {
				out = append(out, 0)
			}
			// Two spaces end the digits; the text behind them can hold any.
			line, _, _ = strings.Cut(strings.TrimLeft(rest, " "), "  ")
			out = out[:off]
		}
		var digits []byte
		for _, b := range []byte(line) {
			if strings.IndexByte("0123456789abcdefABCDEF", b) >= 0 {
				digits = append(digits, b)
			}
		}
		b := make([]byte, len(digits)/2)
		_, _ = hex.Decode(b, digits[:len(digits)/2*2])
		out = append(out, b...)
	}
	return out
}

func init() { command.RegisterBuiltin(New()) }
