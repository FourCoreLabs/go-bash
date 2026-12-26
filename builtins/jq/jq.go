// Package jq implements the `jq` built-in.
//
// Wraps github.com/itchyny/gojq. Honored flags: --raw-input/-R,
// --raw-output/-r, --slurp/-s, --compact/-c, --null-input/-n,
// --from-file/-f, --exit-status/-e, --join-output/-j, --tab, --indent N,
// --arg KEY VAL, --argjson KEY JSON, --slurpfile KEY FILE,
// --rawfile KEY FILE, --args, --jsonargs. --sort-keys/-S is accepted: gojq
// objects have no key order, so output is always sorted.
//
// As in jq, an input the filter fails on is reported and skipped, and the
// inputs after it still run. The exit code is 5 if any input failed (jq gives
// 5 only when the last one did), so a partial result never looks complete.
//
// As in jq, --from-file is a switch rather than an option with a value: the
// first positional argument names the file holding the filter, and the
// remaining positional arguments are input files.
//
// MaxJqIterations is honored via a tick counter wrapped around the
// gojq.Code.Run iterator.
package jq

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	stdstrings "strings"

	"github.com/itchyny/gojq"

	"github.com/FourCoreLabs/go-bash/command"
	"github.com/FourCoreLabs/go-bash/internal/builtinutil"
)

const usage = "jq [OPTIONS] FILTER [FILE...]"
const helpText = `Usage: jq [OPTION]... FILTER [FILE]...
Apply FILTER (a jq program) to each JSON input.

  -c, --compact         compact output (no pretty-printing)
  -r, --raw-output      output strings without JSON quoting
  -R, --raw-input       read raw strings instead of JSON
  -s, --slurp           read inputs into one array
  -n, --null-input      use null as the single input; read with input/inputs
  -e, --exit-status     exit 1 if the last output is false or null, 4 if none
  -j, --join-output     like -r, with no newline after each output
  -S, --sort-keys       accepted; keys are always sorted
      --tab             indent with tabs
      --indent N        indent with N spaces
  -f, --from-file FILE  read FILTER from FILE; every other argument is input
      --arg KEY VAL     bind $KEY to the string VAL
      --argjson KEY VAL bind $KEY to the JSON value VAL
      --slurpfile KEY FILE  bind $KEY to the array of JSON values in FILE
      --rawfile KEY FILE    bind $KEY to the text of FILE
      --args, --jsonargs    remaining arguments fill $ARGS.positional
      --help            show this help

An input the filter fails on is reported and skipped; the exit code is then 5.`

// New returns the jq command.
func New() command.Command { return command.Define("jq", run) }

type options struct {
	raw, join, rawInput, slurp, nullInput, fromFile, exitStatus bool
	indent                                                      string
}

func (o *options) set(flag byte) bool {
	switch flag {
	case 'c':
		o.indent = ""
	case 'r':
		o.raw = true
	case 'j':
		o.raw, o.join = true, true
	case 'R':
		o.rawInput = true
	case 's':
		o.slurp = true
	case 'n':
		o.nullInput = true
	case 'f':
		o.fromFile = true
	case 'e':
		o.exitStatus = true
	case 'S', 'M':
		// Keys are always sorted and output is never coloured.
	default:
		return false
	}
	return true
}

var longFlags = map[string]byte{
	"--compact-output": 'c', "--compact": 'c', "--raw-output": 'r', "--join-output": 'j',
	"--raw-input": 'R', "--slurp": 's', "--null-input": 'n', "--from-file": 'f',
	"--exit-status": 'e', "--sort-keys": 'S', "--monochrome-output": 'M',
}

func run(ctx context.Context, args []string, c *command.Context) command.Result {
	o := options{indent: "  "}
	named := map[string]any{}
	positional := []any{}
	var operands []string // the filter, then input files
	bind := byte(0)       // 'a' after --args, 'j' after --jsonargs

	optionsDone := false
	for i := 1; i < len(args); i++ {
		a := args[i]
		if optionsDone || a == "-" || !stdstrings.HasPrefix(a, "-") {
			switch {
			case len(operands) == 0 || bind == 0:
				operands = append(operands, a)
			case bind == 'a':
				positional = append(positional, a)
			default:
				v, err := parseJSON(a)
				if err != nil {
					return builtinutil.Errorf(c.Stderr, "jq", 2, "--jsonargs %s: %v", a, err)
				}
				positional = append(positional, v)
			}
			continue
		}
		switch a {
		case "--help":
			builtinutil.PrintHelp(c.Stdout, helpText)
			return command.Result{ExitCode: 0}
		case "--":
			optionsDone = true
		case "--args":
			bind = 'a'
		case "--jsonargs":
			bind = 'j'
		case "--tab":
			o.indent = "\t"
		case "--indent":
			if i+1 >= len(args) {
				return builtinutil.UsageError(c.Stderr, usage)
			}
			i++
			n, err := strconv.Atoi(args[i])
			if err != nil || n < 0 || n > 7 {
				return builtinutil.Errorf(c.Stderr, "jq", 2, "--indent takes a number from 0 to 7")
			}
			o.indent = stdstrings.Repeat(" ", n)
		case "--arg", "--argjson", "--slurpfile", "--rawfile":
			if i+2 >= len(args) {
				return builtinutil.UsageError(c.Stderr, usage)
			}
			v, err := namedValue(c, a, args[i+2])
			if err != nil {
				return builtinutil.Errorf(c.Stderr, "jq", 2, "%s %s: %v", a, args[i+1], err)
			}
			named[args[i+1]] = v
			i += 2
		default:
			flags := a[1:]
			if flag, ok := longFlags[a]; ok {
				flags = string(flag)
			}
			for j := range len(flags) {
				if !o.set(flags[j]) {
					return builtinutil.UnknownOption(c.Stderr, a, usage)
				}
			}
		}
	}
	if len(operands) == 0 {
		return builtinutil.UsageError(c.Stderr, usage)
	}
	filter, files := operands[0], operands[1:]
	if o.fromFile {
		// The positional that would have been the filter names its file.
		data, err := readAll(c, []string{filter})
		if err != nil {
			return builtinutil.Errorf(c.Stderr, "jq", 2, "%s: %v", filter, err)
		}
		filter = string(data)
	}

	q, err := gojq.Parse(filter)
	if err != nil {
		return builtinutil.Errorf(c.Stderr, "jq", 3, "%v", err)
	}
	names, values := []string{"$ARGS"}, []any{map[string]any{"named": named, "positional": positional}}
	for name, v := range named {
		names, values = append(names, "$"+name), append(values, v)
	}
	in, err := openInputs(c, files, &o)
	if err != nil {
		return builtinutil.Errorf(c.Stderr, "jq", 2, "%v", err)
	}
	code, err := gojq.Compile(q,
		gojq.WithVariables(names),
		gojq.WithInputIter(in),
		gojq.WithEnvironLoader(func() []string {
			env := make([]string, 0, len(c.Env))
			for k, v := range c.Env {
				env = append(env, k+"="+v)
			}
			return env
		}),
		// gojq objects have no insertion order; keys_unsorted is keys.
		gojq.WithFunction("keys_unsorted", 0, 0, func(v any, _ []any) any { return keysOf(v) }),
	)
	if err != nil {
		return builtinutil.Errorf(c.Stderr, "jq", 3, "%v", err)
	}
	return filterInputs(ctx, c, code, values, in, &o)
}

// maxReportedErrors bounds the errors printed one by one. A filter that is
// wrong for the data fails on every input, and thousands of equal lines would
// hide the output; the rest are counted.
const maxReportedErrors = 5

func filterInputs(ctx context.Context, c *command.Context, code *gojq.Code, values []any, in *inputs, o *options) command.Result {
	maxIter, tick := c.Limits.MaxJqIterations, 0
	failed, exit := 0, 0
	var last any
	hasOutput := false
	for {
		var input any
		if !o.nullInput {
			v, ok := in.Next()
			if !ok {
				break
			}
			if err, bad := v.(error); bad {
				return builtinutil.Errorf(c.Stderr, "jq", 2, "%v", err)
			}
			input = v
		}
		number := in.count
		iter := code.RunWithContext(ctx, input, values...)
		for {
			tick++
			if maxIter > 0 && tick > maxIter {
				return builtinutil.Errorf(c.Stderr, "jq", 5, "MaxJqIterations exceeded: output stops at input %d", number)
			}
			v, ok := iter.Next()
			if !ok {
				break
			}
			err, isErr := v.(error)
			if !isErr {
				last, hasOutput = v, true
				if err := emit(c.Stdout, v, o); err != nil {
					return builtinutil.Errorf(c.Stderr, "jq", 2, "%v", err)
				}
				continue
			}
			var halt *gojq.HaltError
			if errors.As(err, &halt) {
				if msg := halt.Value(); msg != nil {
					if s, ok := msg.(string); ok {
						_, _ = io.WriteString(c.Stderr, s)
					} else {
						_ = emit(c.Stderr, msg, &options{})
					}
				}
				return command.Result{ExitCode: halt.ExitCode()}
			}
			if ctx.Err() != nil {
				return builtinutil.Errorf(c.Stderr, "jq", 5, "%v", err)
			}
			if in.err != nil {
				return builtinutil.Errorf(c.Stderr, "jq", 2, "%v", in.err)
			}
			failed++
			exit = 5
			if failed <= maxReportedErrors {
				where := ""
				if !o.nullInput {
					where = fmt.Sprintf(" (input %d is %s)", number, describe(input))
				}
				_ = builtinutil.Errorf(c.Stderr, "jq", 5, "%v%s", err, where)
			}
			break
		}
		if o.nullInput {
			break
		}
	}
	if more := failed - maxReportedErrors; more > 0 {
		_ = builtinutil.Errorf(c.Stderr, "jq", 5, "%d more inputs failed; %d of %d failed in all", more, failed, in.count)
	}
	if exit == 0 && o.exitStatus {
		switch {
		case !hasOutput:
			exit = 4
		case last == nil || last == false:
			exit = 1
		}
	}
	return command.Result{ExitCode: exit}
}

// describe names an input's type and, for an object, its keys: what a caller
// needs to correct a filter that expected something else.
func describe(v any) string {
	switch t := v.(type) {
	case nil:
		return "null"
	case bool:
		return "a boolean"
	case string:
		return "a string"
	case []any:
		if len(t) == 0 {
			return "an empty array"
		}
		return fmt.Sprintf("an array of %d, the first %s", len(t), describe(t[0]))
	case map[string]any:
		if len(t) == 0 {
			return "an empty object"
		}
		const maxKeys = 20
		keys := slices.Sorted(maps.Keys(t))
		more := ""
		if len(keys) > maxKeys {
			more = fmt.Sprintf(" and %d more", len(keys)-maxKeys)
			keys = keys[:maxKeys]
		}
		for i, k := range keys {
			keys[i] = printableKey(k)
		}
		return "an object with keys " + stdstrings.Join(keys, ", ") + more
	}
	return "a number"
}

// printableKey keeps a key from the data short and on one line: these messages
// are read as diagnostics, not as data.
func printableKey(k string) string {
	const maxLen = 40
	if r := []rune(k); len(r) > maxLen {
		k = string(r[:maxLen]) + "..."
	}
	if quoted := strconv.Quote(k); stdstrings.ContainsAny(k, " ,") || quoted != `"`+k+`"` {
		return quoted
	}
	return k
}

func keysOf(v any) any {
	switch t := v.(type) {
	case map[string]any:
		out := make([]any, 0, len(t))
		for _, k := range slices.Sorted(maps.Keys(t)) {
			out = append(out, k)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i := range t {
			out[i] = i
		}
		return out
	}
	return fmt.Errorf("keys_unsorted cannot be applied to: %s", gojq.Preview(v))
}

func namedValue(c *command.Context, option, value string) (any, error) {
	switch option {
	case "--arg":
		return value, nil
	case "--argjson":
		return parseJSON(value)
	}
	data, err := readAll(c, []string{value})
	if err != nil {
		return nil, err
	}
	if option == "--rawfile" {
		return string(data), nil
	}
	return decodeAll(data)
}

func parseJSON(s string) (any, error) {
	vals, err := decodeAll([]byte(s))
	if err != nil {
		return nil, err
	}
	if len(vals) != 1 {
		return nil, fmt.Errorf("expected one JSON value, got %d", len(vals))
	}
	return vals[0], nil
}

func emit(w io.Writer, v any, o *options) error {
	if s, ok := v.(string); ok && o.raw {
		if !o.join {
			s += "\n"
		}
		_, err := io.WriteString(w, s)
		return err
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", o.indent)
	if err := enc.Encode(v); err != nil {
		return err
	}
	out := buf.Bytes()
	if o.join {
		out = bytes.TrimSuffix(out, []byte("\n"))
	}
	_, err := w.Write(out)
	return err
}

// inputs yields the program's inputs one at a time: to the main loop, and to
// the filter's own input and inputs calls.
type inputs struct {
	next  func() (any, error) // io.EOF at the end
	count int
	err   error // the error that ended the inputs early
}

func (in *inputs) Next() (any, bool) {
	if in.err != nil {
		return nil, false
	}
	v, err := in.next()
	if err == io.EOF {
		return nil, false
	}
	if err != nil {
		in.err = err
		return err, true
	}
	in.count++
	return v, true
}

func openInputs(c *command.Context, files []string, o *options) (*inputs, error) {
	// -n without files reads stdin only if the filter asks for an input: a
	// filter that ignores its input must not wait for one.
	var data []byte
	loaded := false
	load := func() (err error) {
		if !loaded {
			loaded = true
			data, err = readAll(c, files)
		}
		return err
	}
	if !o.nullInput || len(files) > 0 {
		if err := load(); err != nil {
			return nil, err
		}
	}
	once := func(value func() (any, error)) *inputs {
		done := false
		return &inputs{next: func() (any, error) {
			if done {
				return nil, io.EOF
			}
			done = true
			if err := load(); err != nil {
				return nil, err
			}
			return value()
		}}
	}
	switch {
	case o.rawInput && o.slurp:
		return once(func() (any, error) { return string(data), nil }), nil
	case o.slurp:
		return once(func() (any, error) {
			vals, err := decodeAll(data)
			return vals, err
		}), nil
	case o.rawInput:
		return &inputs{next: func() (any, error) {
			if err := load(); err != nil {
				return nil, err
			}
			if len(data) == 0 {
				return nil, io.EOF
			}
			line, rest, _ := bytes.Cut(data, []byte("\n"))
			data = rest
			return string(line), nil
		}}, nil
	}
	var dec *json.Decoder
	return &inputs{next: func() (any, error) {
		if dec == nil {
			if err := load(); err != nil {
				return nil, err
			}
			dec = newDecoder(data)
		}
		return decode(dec)
	}}, nil
}

func readAll(c *command.Context, files []string) ([]byte, error) {
	return builtinutil.ReadAllInputs(c, files)
}

func newDecoder(data []byte) *json.Decoder {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	return dec
}

func decode(dec *json.Decoder) (any, error) {
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	return fromNumber(v), nil
}

func decodeAll(data []byte) ([]any, error) {
	dec := newDecoder(data)
	out := []any{}
	for {
		v, err := decode(dec)
		if err == io.EOF {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
}

// fromNumber converts json.Number values to float64/int. gojq accepts
// any numeric type but expects native Go numerics for arithmetic. The
// decoder's own maps and slices are converted in place.
func fromNumber(v any) any {
	switch t := v.(type) {
	case json.Number:
		if i, err := t.Int64(); err == nil {
			return int(i)
		}
		f, _ := t.Float64()
		return f
	case map[string]any:
		for k, vv := range t {
			t[k] = fromNumber(vv)
		}
		return t
	case []any:
		for i, vv := range t {
			t[i] = fromNumber(vv)
		}
		return t
	default:
		return t
	}
}

func init() { command.RegisterBuiltin(New()) }
