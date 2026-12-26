// Package sort implements the `sort` built-in with GNU ordering in the C
// locale.
//
// Ordering flags (global, or as modifiers on one key): -n numeric, -g general
// numeric, -h human sizes, -V version, -M month, -d dictionary, -f fold case,
// -b ignore leading blanks, -r reverse. Also -k KEYDEF (repeatable), -t SEP,
// -u unique, -s stable, -c check, -o FILE, -z NUL-delimited records, and -m
// (accepted; the inputs are sorted anyway).
//
// Without -t a key starts at the first non-blank of its field, as if -b were
// given, so column padding never changes the order.
package sort

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/FourCoreLabs/go-bash/command"
	"github.com/FourCoreLabs/go-bash/internal/builtinutil"
)

const usage = "sort [-nghVMdfbrusczm] [-k START[,END][FLAGS]]... [-t SEP] [-o FILE] [FILE...]"
const helpText = `Usage: sort [OPTION]... [FILE]...
Write sorted concatenation of all FILE(s) to standard output.

  -n, --numeric-sort       compare according to string numerical value
  -g, --general-numeric-sort  compare numbers written like 1e3 or -2.5
  -b, --ignore-leading-blanks
  -r, --reverse            reverse the result of comparisons
  -u, --unique             output only unique lines
  -k, --key=KEYDEF         sort via a key, START[.CHAR][FLAGS][,END[.CHAR][FLAGS]];
                           repeat -k for tie-breaks, e.g. -k1,1 -k3,3nr
  -t, --field-separator=SEP   use SEP instead of non-blank to blank transition
  -d, --dictionary-order  consider only blanks and ASCII alphanumeric characters
  -M, --month-sort        compare (unknown) < JAN < ... < DEC
  -o, --output=FILE       write result to FILE instead of stdout
  -f, --ignore-case
  -V, --version-sort
  -h, --human-numeric-sort
  -s, --stable             stable sort
  -c, --check
  -m, --merge              merge already sorted files; do not sort
  -z, --zero-terminated    line delimiter is NUL, not newline`

// ordering is one set of comparison flags: the global one or a key's own.
type ordering struct {
	numeric, general, human, version, month    bool
	dictionary, foldCase, skipBlanks, reversed bool
}

// key is one -k definition. Fields and characters are 1-based; endField 0
// means the end of the line and endChar 0 the end of endField.
type key struct {
	startField, startChar int
	endField, endChar     int
	order                 ordering
}

type opts struct {
	order                       ordering
	unique, stable, check, zero bool
	keys                        []key
	sep                         string
	output                      string
}

var longFlags = map[string]byte{
	"--numeric-sort": 'n', "--general-numeric-sort": 'g', "--human-numeric-sort": 'h',
	"--version-sort": 'V', "--month-sort": 'M', "--dictionary-order": 'd',
	"--ignore-case": 'f', "--ignore-leading-blanks": 'b', "--reverse": 'r',
	"--unique": 'u', "--stable": 's', "--check": 'c', "--merge": 'm', "--zero-terminated": 'z',
}

// New returns the sort command.
func New() command.Command { return command.Define("sort", run) }

func run(_ context.Context, args []string, c *command.Context) command.Result {
	var o opts
	var files []string
	args = builtinutil.ExpandShortOptions(args, "kto", false, "--key", "--field-separator", "--output")
	for i := 1; i < len(args); i++ {
		a := args[i]
		if a == "--help" {
			builtinutil.PrintHelp(c.Stdout, helpText)
			return command.Result{}
		}
		if a == "--" {
			files = append(files, args[i+1:]...)
			break
		}
		if a == "-" || !strings.HasPrefix(a, "-") {
			files = append(files, a)
			continue
		}
		name, value, hasValue := strings.Cut(a, "=")
		switch name {
		case "-k", "--key", "-t", "--field-separator", "-o", "--output":
			if !hasValue {
				if i+1 >= len(args) {
					return builtinutil.UsageError(c.Stderr, usage)
				}
				i++
				value = args[i]
			}
			switch name {
			case "-k", "--key":
				k, err := parseKey(value)
				if err != nil {
					return builtinutil.Errorf(c.Stderr, "sort", 2, "%v", err)
				}
				o.keys = append(o.keys, k)
			case "-t", "--field-separator":
				o.sep = builtinutil.FieldDelimiter(value)
			default:
				o.output = value
			}
			continue
		}
		flag, ok := longFlags[a]
		if !ok && len(a) == 2 {
			flag = a[1]
		}
		if !o.set(flag) {
			return builtinutil.UnknownOption(c.Stderr, a, usage)
		}
	}
	// A key without its own flags inherits the global ones.
	for i := range o.keys {
		if o.keys[i].order == (ordering{}) {
			o.keys[i].order = o.order
		}
	}
	if len(files) == 0 {
		files = []string{"-"}
	}
	delim := byte('\n')
	if o.zero {
		delim = 0
	}
	// Split per file: a file without a final newline must not join its last
	// line to the next file's first.
	var lines []string
	for _, f := range files {
		data, err := builtinutil.ReadAllInputs(c, []string{f})
		if err != nil {
			return builtinutil.Errorf(c.Stderr, "sort", 2, "%v", err)
		}
		lines = append(lines, splitDelim(string(data), delim)...)
	}
	if o.check {
		for i := 1; i < len(lines); i++ {
			d := o.compare(lines[i-1], lines[i])
			if d > 0 || d == 0 && o.unique {
				return builtinutil.Errorf(c.Stderr, "sort", 1, "disorder")
			}
		}
		return command.Result{}
	}
	slices.SortStableFunc(lines, o.compare)
	if o.unique {
		lines = slices.CompactFunc(lines, func(a, b string) bool { return o.compare(a, b) == 0 })
	}
	var out bytes.Buffer
	for _, line := range lines {
		_, _ = out.WriteString(line)
		_ = out.WriteByte(delim)
	}
	if o.output != "" {
		if err := c.FS.WriteFile(builtinutil.ResolvePath(c.Cwd, o.output), out.Bytes(), 0o644); err != nil {
			return builtinutil.Errorf(c.Stderr, "sort", 2, "%s: %v", o.output, err)
		}
	} else {
		_, _ = c.Stdout.Write(out.Bytes())
	}
	return command.Result{}
}

func (o *opts) set(flag byte) bool {
	switch flag {
	case 'u':
		o.unique = true
	case 's':
		o.stable = true
	case 'c':
		o.check = true
	case 'z':
		o.zero = true
	case 'm':
		// The inputs are sorted anyway.
	default:
		return o.order.set(flag)
	}
	return true
}

func (o *ordering) set(flag byte) bool {
	switch flag {
	case 'n':
		o.numeric = true
	case 'g':
		o.general = true
	case 'h':
		o.human = true
	case 'V':
		o.version = true
	case 'M':
		o.month = true
	case 'd':
		o.dictionary = true
	case 'f':
		o.foldCase = true
	case 'b':
		o.skipBlanks = true
	case 'r':
		o.reversed = true
	default:
		return false
	}
	return true
}

// parseKey reads START[.CHAR][FLAGS][,END[.CHAR][FLAGS]].
func parseKey(def string) (key, error) {
	var k key
	start, end, hasEnd := strings.Cut(def, ",")
	field, char, err := parseKeyPos(start, &k.order)
	if err == nil && (field < 1 || char == 0) {
		err = fmt.Errorf("fields and characters count from 1")
	}
	k.startField, k.startChar = field, max(char, 1)
	if err == nil && hasEnd {
		field, char, err = parseKeyPos(end, &k.order)
		if err == nil && field < 1 {
			err = fmt.Errorf("fields count from 1")
		}
		k.endField, k.endChar = field, max(char, 0)
	}
	if err != nil {
		return key{}, fmt.Errorf("invalid key %q: %v", def, err)
	}
	return k, nil
}

// parseKeyPos reads FIELD[.CHAR][FLAGS]; char is -1 when absent.
func parseKeyPos(s string, order *ordering) (field, char int, err error) {
	number := func() (int, error) {
		n := 0
		for n < len(s) && s[n] >= '0' && s[n] <= '9' {
			n++
		}
		v, err := strconv.Atoi(s[:n])
		if err != nil {
			return 0, fmt.Errorf("expected a number at %q", s)
		}
		s = s[n:]
		return v, nil
	}
	char = -1
	if field, err = number(); err != nil {
		return 0, 0, err
	}
	if strings.HasPrefix(s, ".") {
		s = s[1:]
		if char, err = number(); err != nil {
			return 0, 0, err
		}
	}
	for i := range len(s) {
		if !order.set(s[i]) {
			return 0, 0, fmt.Errorf("unknown flag %q", s[i:i+1])
		}
	}
	return field, char, nil
}

func splitDelim(s string, delim byte) []string {
	if s == "" {
		return nil
	}
	var out []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == delim {
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	if start < len(s) {
		out = append(out, s[start:])
	}
	return out
}

// compare orders two lines. Lines whose keys are all equal are ordered by their
// bytes, unless -s asks for input order or -u for one line per key.
func (o *opts) compare(a, b string) int {
	d := 0
	if len(o.keys) == 0 {
		d = o.order.compare(a, b)
	}
	for i := 0; i < len(o.keys) && d == 0; i++ {
		k := &o.keys[i]
		d = k.order.compare(k.extract(a, o.sep), k.extract(b, o.sep))
	}
	if d != 0 || o.stable || o.unique {
		return d
	}
	d = strings.Compare(a, b)
	if o.order.reversed {
		return -d
	}
	return d
}

func isBlank(c byte) bool { return c == ' ' || c == '\t' }

// fieldBounds returns the byte range of the 1-based field n; past the last
// field both ends are len(line).
func fieldBounds(line, sep string, n int) (start, end int) {
	for ; ; n-- {
		if sep == "" {
			for start < len(line) && isBlank(line[start]) {
				start++
			}
			end = start
			for end < len(line) && !isBlank(line[end]) {
				end++
			}
		} else if i := strings.Index(line[start:], sep); i >= 0 {
			end = start + i
		} else {
			end = len(line)
		}
		if n <= 1 {
			return start, end
		}
		if end == len(line) {
			return end, end
		}
		start = end + len(sep)
	}
}

func (k *key) extract(line, sep string) string {
	start, _ := fieldBounds(line, sep, k.startField)
	if k.order.skipBlanks {
		for start < len(line) && isBlank(line[start]) {
			start++
		}
	}
	start = min(start+k.startChar-1, len(line))
	end := len(line)
	if k.endField > 0 {
		endStart, fieldEnd := fieldBounds(line, sep, k.endField)
		end = fieldEnd
		if k.endChar > 0 {
			end = min(endStart+k.endChar, len(line))
		}
	}
	// A range that ends before it starts (-k3,1) is an empty key.
	return line[start:max(start, end)]
}

func (o ordering) compare(a, b string) int {
	if o.skipBlanks {
		a, b = strings.TrimLeft(a, " \t"), strings.TrimLeft(b, " \t")
	}
	if o.dictionary {
		a, b = dictionaryOrder(a), dictionaryOrder(b)
	}
	if o.foldCase {
		a, b = strings.ToUpper(a), strings.ToUpper(b)
	}
	var d int
	switch {
	case o.numeric:
		d = compareNumeric(a, b)
	case o.general:
		d = compareGeneral(a, b)
	case o.human:
		d = cmp.Compare(humanParse(a), humanParse(b))
	case o.month:
		d = monthNumber(a) - monthNumber(b)
	case o.version:
		d = versionCompare(a, b)
	default:
		d = strings.Compare(a, b)
	}
	if o.reversed {
		return -d
	}
	return d
}

// decimalPrefix splits the decimal number that starts s, after blanks, into
// sign, integer digits without leading zeros and fraction digits without
// trailing zeros. Text after the number is ignored and a missing number is
// zero, so "12 host" is 12 and "host" is 0. rest is what follows the number.
func decimalPrefix(s string) (negative bool, whole, frac, rest string) {
	s = strings.TrimLeft(s, " \t")
	if strings.HasPrefix(s, "-") {
		negative = true
		s = s[1:]
	}
	i := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	whole, rest = strings.TrimLeft(s[:i], "0"), s[i:]
	if strings.HasPrefix(rest, ".") {
		i = 1
		for i < len(rest) && rest[i] >= '0' && rest[i] <= '9' {
			i++
		}
		frac, rest = strings.TrimRight(rest[1:i], "0"), rest[i:]
	}
	if whole == "" && frac == "" {
		negative = false
	}
	return negative, whole, frac, rest
}

// compareNumeric compares digit strings, not floats, so 64-bit IDs and
// nanosecond timestamps keep every digit.
func compareNumeric(a, b string) int {
	negA, wholeA, fracA, _ := decimalPrefix(a)
	negB, wholeB, fracB, _ := decimalPrefix(b)
	if negA != negB {
		if negA {
			return -1
		}
		return 1
	}
	d := cmp.Or(cmp.Compare(len(wholeA), len(wholeB)), strings.Compare(wholeA, wholeB), strings.Compare(fracA, fracB))
	if negA {
		return -d
	}
	return d
}

// compareGeneral is -g. As in GNU sort, text that starts with no number sorts
// before every number.
func compareGeneral(a, b string) int {
	fa, okA := floatPrefix(a)
	fb, okB := floatPrefix(b)
	if okA != okB {
		if okB {
			return -1
		}
		return 1
	}
	return cmp.Compare(fa, fb)
}

func floatPrefix(s string) (float64, bool) {
	s = strings.TrimLeft(s, " \t")
	end := 0
	for end < len(s) && strings.IndexByte("0123456789+-.eE", s[end]) >= 0 {
		end++
	}
	for ; end > 0; end-- {
		if f, err := strconv.ParseFloat(s[:end], 64); err == nil {
			return f, true
		}
	}
	return 0, false
}

// Match upstream's [^a-zA-Z0-9\s] filter, not Unicode letters/digits.
func dictionaryOrder(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || unicode.IsSpace(r) || r == '\uFEFF' {
			return r
		}
		return -1
	}, s)
}

func monthNumber(s string) int {
	s = strings.ToLower(strings.TrimSpace(s))
	if len(s) < 3 {
		return 0
	}
	for i, month := range []string{"jan", "feb", "mar", "apr", "may", "jun", "jul", "aug", "sep", "oct", "nov", "dec"} {
		if s[:3] == month {
			return i + 1
		}
	}
	return 0
}

// humanParse reads a size such as 1.5K, 900 or 10MB; text after it is ignored.
func humanParse(s string) float64 {
	negative, whole, frac, rest := decimalPrefix(s)
	v, _ := strconv.ParseFloat("0"+whole+"."+frac+"0", 64)
	if rest != "" {
		if i := strings.IndexByte("KMGTPEZY", rest[0]); i >= 0 {
			for range i + 1 {
				v *= 1024
			}
		} else if rest[0] == 'k' {
			v *= 1024
		}
	}
	if negative {
		return -v
	}
	return v
}

// versionCompare implements a semver-ish ordering: split on
// non-alphanumeric boundaries, compare numeric parts numerically and
// alpha parts lexically.
func versionCompare(a, b string) int {
	ta, tb := tokVersion(a), tokVersion(b)
	for i := 0; i < len(ta) && i < len(tb); i++ {
		na, isNumA := atoiOK(ta[i])
		nb, isNumB := atoiOK(tb[i])
		switch {
		case isNumA && isNumB:
			switch {
			case na < nb:
				return -1
			case na > nb:
				return 1
			}
		case isNumA:
			return -1
		case isNumB:
			return 1
		default:
			if c := strings.Compare(ta[i], tb[i]); c != 0 {
				return c
			}
		}
	}
	switch {
	case len(ta) < len(tb):
		return -1
	case len(ta) > len(tb):
		return 1
	}
	return 0
}

func tokVersion(s string) []string {
	var out []string
	i := 0
	for i < len(s) {
		// digit run
		if s[i] >= '0' && s[i] <= '9' {
			j := i
			for j < len(s) && s[j] >= '0' && s[j] <= '9' {
				j++
			}
			out = append(out, s[i:j])
			i = j
			continue
		}
		// alpha run
		if isAlpha(s[i]) {
			j := i
			for j < len(s) && isAlpha(s[j]) {
				j++
			}
			out = append(out, s[i:j])
			i = j
			continue
		}
		i++ // skip non-alphanumeric
	}
	return out
}

func isAlpha(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

func atoiOK(s string) (int64, bool) {
	v, err := strconv.ParseInt(s, 10, 64)
	return v, err == nil
}

func init() { command.RegisterBuiltin(New()) }
