// Package wc implements the `wc` built-in.
//
// Flags: -l lines, -w words, -c bytes, -m chars, -L max-line-length.
package wc

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/FourCoreLabs/go-bash/command"
	"github.com/FourCoreLabs/go-bash/internal/builtinutil"
)

const usage = "wc [-lwcmL] [FILE...]"
const helpText = `Usage: wc [OPTION]... [FILE]...
Print newline, word, and byte counts for each FILE.

  -c, --bytes            print the byte counts
  -m, --chars            print the character counts
  -l, --lines            print the newline counts
  -L, --max-line-length  print the maximum display width
  -w, --words            print the word counts`

type opts struct {
	lines, words, bytes, chars, maxLine bool
}

type counts struct {
	lines, words, bytes, chars, maxLine int
}

// New returns the wc command.
func New() command.Command { return command.Define("wc", run) }

func run(_ context.Context, args []string, c *command.Context) command.Result {
	var o opts
	var files []string
	i := 1
	for ; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--help":
			builtinutil.PrintHelp(c.Stdout, helpText)
			return command.Result{ExitCode: 0}
		case a == "-l", a == "--lines":
			o.lines = true
		case a == "-w", a == "--words":
			o.words = true
		case a == "-c", a == "--bytes":
			o.bytes = true
		case a == "-m", a == "--chars":
			o.chars = true
		case a == "-L", a == "--max-line-length":
			o.maxLine = true
		case a == "--":
			i++
			files = append(files, args[i:]...)
			goto run
		case strings.HasPrefix(a, "-") && len(a) > 1:
			if !bundle(a, &o) {
				return builtinutil.UsageError(c.Stderr, usage)
			}
		default:
			files = append(files, a)
		}
	}
run:
	// default: -l -w -c
	if !o.lines && !o.words && !o.bytes && !o.chars && !o.maxLine {
		o.lines, o.words, o.bytes = true, true, true
	}
	if len(files) == 0 {
		files = []string{"-"}
	}
	exit := 0
	var total counts
	type row struct {
		counts
		label string
	}
	var rows []row
	stdin := false
	for _, f := range files {
		cnts, err := count(c, f)
		if err != nil {
			_, _ = fmt.Fprintf(c.Stderr, "wc: %s: %v\n", f, err)
			exit = 1
			continue
		}
		total.lines += cnts.lines
		total.words += cnts.words
		total.bytes += cnts.bytes
		total.chars += cnts.chars
		if cnts.maxLine > total.maxLine {
			total.maxLine = cnts.maxLine
		}
		label := f
		if label == "-" {
			label = ""
			stdin = true
		}
		rows = append(rows, row{cnts, label})
	}
	if len(files) > 1 {
		rows = append(rows, row{total, "total"})
	}
	// Column width as in GNU wc: none for a single number, so that
	// n=$(wc -l < f) is "5" and not "      5", else room for the byte total.
	width := len(strconv.Itoa(total.bytes))
	if stdin {
		width = max(width, 7)
	}
	if len(files) == 1 && len(o.columns(total)) == 1 {
		width = 1
	}
	for _, r := range rows {
		var line strings.Builder
		for i, n := range o.columns(r.counts) {
			if i > 0 {
				line.WriteByte(' ')
			}
			fmt.Fprintf(&line, "%*d", width, n)
		}
		if r.label != "" {
			line.WriteString(" " + r.label)
		}
		_, _ = fmt.Fprintln(c.Stdout, line.String())
	}
	return command.Result{ExitCode: exit}
}

// columns returns the selected counts in the order they are printed.
func (o *opts) columns(c counts) []int {
	var out []int
	for _, col := range []struct {
		on bool
		n  int
	}{{o.lines, c.lines}, {o.words, c.words}, {o.chars, c.chars}, {o.bytes, c.bytes}, {o.maxLine, c.maxLine}} {
		if col.on {
			out = append(out, col.n)
		}
	}
	return out
}

func count(c *command.Context, name string) (counts, error) {
	r, closer, err := builtinutil.OpenInput(c, name)
	if err != nil {
		return counts{}, err
	}
	if closer != nil {
		defer func() { _ = closer.Close() }()
	}
	data, err := io.ReadAll(r)
	if err != nil {
		return counts{}, err
	}
	var cn counts
	cn.bytes = len(data)
	cn.chars = utf8.RuneCount(data)
	// lines = number of \n
	curLine := 0
	inWord := false
	for i := 0; i < len(data); {
		r, sz := utf8.DecodeRune(data[i:])
		if r == '\n' {
			if curLine > cn.maxLine {
				cn.maxLine = curLine
			}
			cn.lines++
			curLine = 0
		} else {
			curLine++
		}
		if unicode.IsSpace(r) {
			if inWord {
				cn.words++
				inWord = false
			}
		} else {
			inWord = true
		}
		i += sz
	}
	if inWord {
		cn.words++
	}
	if curLine > cn.maxLine {
		cn.maxLine = curLine
	}
	return cn, nil
}

func bundle(a string, o *opts) bool {
	for _, ch := range a[1:] {
		switch ch {
		case 'l':
			o.lines = true
		case 'w':
			o.words = true
		case 'c':
			o.bytes = true
		case 'm':
			o.chars = true
		case 'L':
			o.maxLine = true
		default:
			return false
		}
	}
	return true
}

func init() { command.RegisterBuiltin(New()) }
