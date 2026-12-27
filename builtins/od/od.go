// Package od implements the `od` built-in with GNU's output.
package od

import (
	"bytes"
	"cmp"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"

	"github.com/FourCoreLabs/go-bash/command"
	"github.com/FourCoreLabs/go-bash/internal/builtinutil"
)

const usage = "od [-A radix] [-t TYPE]... [-j BYTES] [-N BYTES] [-v] [-w[COLS]] [-bcdosxi] [FILE...]"
const helpText = `Usage: od [OPTION]... [FILE]...
Write an unambiguous representation, octal bytes by default, of FILE to stdout.

  -A, --address-radix=RADIX   d, o, x, n
  -t, --format=TYPE           a, c, or one of d o u x f and a size in bytes, such as
                              x1, u4 or f8 (C, S, I and L are sizes too); a z behind
                              it adds the text of the line; it can be given several times
  -j, --skip-bytes=BYTES      skip BYTES input bytes first
  -N, --read-bytes=BYTES      limit dump to BYTES input bytes
      --endian={big|little}   swap input bytes according the order
  -v, --output-duplicates     do not use * to mark line suppression
  -w, --width[=BYTES]         output BYTES bytes per output line (default 16)

  -b is -t o1, -c is -t c, -d is -t u2, -i is -t d4, -l is -t d8,
  -o is -t o2, -s is -t d2, -x is -t x2
BYTES is hex with 0x in front, and may have b (512), K or M behind it.`

// New returns the od command.
func New() command.Command { return command.Define("od", run) }

// format is one way to show the bytes of a line.
type format struct {
	kind  byte // a c d o u x f
	size  int
	text  bool // the z
	field int  // characters of one value, without the space before it
}

var short = map[byte]string{'b': "o1", 'c': "c", 'd': "u2", 'i': "d4", 'l': "d8", 'o': "o2", 's': "d2", 'x': "x2"}

type options struct {
	addr       byte
	formats    []format
	skip, most int64
	width      int
	all        bool
	order      binary.ByteOrder
}

func run(_ context.Context, args []string, c *command.Context) command.Result {
	o := options{addr: 'o', most: -1, width: 16, order: binary.LittleEndian}
	var files []string
	fail := func(form string, a ...any) command.Result {
		return builtinutil.Errorf(c.Stderr, "od", 1, form, a...)
	}
	for i := 1; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			files = append(files, args[i+1:]...)
			break
		}
		if a == "--help" {
			builtinutil.PrintHelp(c.Stdout, helpText)
			return command.Result{}
		}
		if len(a) < 2 || a[0] != '-' {
			files = append(files, a)
			continue
		}
		if strings.HasPrefix(a, "--") {
			name, value, has := strings.Cut(a[2:], "=")
			flag := map[string]byte{"address-radix": 'A', "format": 't', "skip-bytes": 'j', "read-bytes": 'N', "width": 'w', "output-duplicates": 'v', "endian": 'E'}[name]
			if flag == 0 {
				return builtinutil.UsageError(c.Stderr, usage)
			}
			if !has && flag != 'w' && flag != 'v' {
				if i++; i == len(args) {
					return builtinutil.UsageError(c.Stderr, usage)
				}
				value = args[i]
			}
			if err := o.set(flag, value); err != nil {
				return fail("%v", err)
			}
			continue
		}
		for k := 1; k < len(a); k++ {
			value := ""
			if strings.IndexByte("AtjNw", a[k]) >= 0 {
				value = a[k+1:]
				if value == "" && a[k] != 'w' {
					if i++; i == len(args) {
						return builtinutil.UsageError(c.Stderr, usage)
					}
					value = args[i]
				}
			} else if a[k] != 'v' && short[a[k]] == "" {
				return builtinutil.UsageError(c.Stderr, usage)
			}
			if err := o.set(a[k], value); err != nil {
				return fail("%v", err)
			}
			if strings.IndexByte("AtjNw", a[k]) >= 0 {
				break
			}
		}
	}
	if len(o.formats) == 0 {
		_ = o.set('t', "o2")
	}
	for _, f := range o.formats {
		if o.width%f.size != 0 {
			return fail("invalid width %d: a value has %d bytes", o.width, f.size)
		}
	}
	data, err := builtinutil.ReadAllInputs(c, files)
	if err != nil {
		return fail("%v", err)
	}
	if o.skip > int64(len(data)) {
		return fail("cannot skip past end of combined input")
	}
	data = data[o.skip:]
	if o.most >= 0 && o.most < int64(len(data)) {
		data = data[:o.most]
	}
	o.dump(c.Stdout, data)
	return command.Result{}
}

func (o *options) set(flag byte, value string) error {
	switch flag {
	case 'v':
		o.all = true
	case 'A':
		if len(value) != 1 || strings.IndexByte("doxn", value[0]) < 0 {
			return fmt.Errorf("invalid output address radix '%s'; it must be one character from [doxn]", value)
		}
		o.addr = value[0]
	case 'j', 'N':
		n, err := size(value)
		if err != nil {
			return fmt.Errorf("invalid -%c argument '%s'", flag, value)
		}
		if flag == 'j' {
			o.skip = n
		} else {
			o.most = n
		}
	case 'w':
		n, err := size(cmp.Or(value, "32"))
		if err != nil || n < 1 || n > 1<<20 {
			return fmt.Errorf("invalid -w argument '%s'", value)
		}
		o.width = int(n)
	case 'E':
		switch value {
		case "big":
			o.order = binary.BigEndian
		case "little":
			o.order = binary.LittleEndian
		default:
			return fmt.Errorf("invalid argument '%s' for '--endian'", value)
		}
	case 't':
		return o.types(value)
	default:
		return o.types(short[flag])
	}
	return nil
}

func size(s string) (int64, error) {
	hex := strings.HasPrefix(s, "0x") || strings.HasPrefix(s, "0X")
	unit := int64(1)
	for _, u := range []struct {
		end string
		n   int64
	}{{"KiB", 1 << 10}, {"MiB", 1 << 20}, {"kB", 1000}, {"KB", 1000}, {"MB", 1000000}, {"K", 1 << 10}, {"k", 1 << 10}, {"M", 1 << 20}, {"m", 1 << 20}, {"b", 512}} {
		if !(hex && u.end == "b") && strings.HasSuffix(s, u.end) {
			s, unit = strings.TrimSuffix(s, u.end), u.n
			break
		}
	}
	n, err := strconv.ParseInt(s, 0, 64)
	if err != nil || n < 0 || n > math.MaxInt64/unit {
		return 0, errors.New("not a size")
	}
	return n * unit, nil
}

// types reads a TYPE, which can be several in a row: x1c, or x4z.
func (o *options) types(s string) error {
	if s == "" {
		return errors.New("invalid type string ''")
	}
	for i := 0; i < len(s); {
		f := format{kind: s[i], size: 1}
		i++
		switch f.kind {
		case 'a', 'c':
			f.field = 3
		case 'd', 'o', 'u', 'x', 'f':
			f.size = 4
			if f.kind == 'f' {
				f.size = 8
			}
			if n := strings.IndexByte("CSILFD", at(s, i)); i < len(s) && n >= 0 {
				f.size = []int{1, 2, 4, 8, 4, 8}[n]
				i++
			} else {
				from := i
				for i < len(s) && s[i] >= '0' && s[i] <= '9' {
					i++
				}
				if from < i {
					f.size, _ = strconv.Atoi(s[from:i])
				}
			}
			f.field = map[string]int{"d1": 4, "d2": 6, "d4": 11, "d8": 20, "u1": 3, "u2": 5, "u4": 10, "u8": 20,
				"o1": 3, "o2": 6, "o4": 11, "o8": 22, "x1": 2, "x2": 4, "x4": 8, "x8": 16, "f4": 15, "f8": 24}[fmt.Sprintf("%c%d", f.kind, f.size)]
			if f.field == 0 {
				return fmt.Errorf("invalid type string '%s': there is no %d-byte type %c", s, f.size, f.kind)
			}
		default:
			return fmt.Errorf("invalid character '%c' in type string '%s'", f.kind, s)
		}
		if at(s, i) == 'z' {
			f.text = true
			i++
		}
		o.formats = append(o.formats, f)
	}
	return nil
}

func at(s string, i int) byte {
	if i < len(s) {
		return s[i]
	}
	return 0
}

func (o *options) address(off int64) string {
	switch o.addr {
	case 'd':
		return fmt.Sprintf("%07d", off)
	case 'x':
		return fmt.Sprintf("%06x", off)
	case 'n':
		return ""
	}
	return fmt.Sprintf("%07o", off)
}

func (o *options) dump(w io.Writer, data []byte) {
	// Values of different sizes are lined up: the widest decides.
	block := 1
	for _, f := range o.formats {
		block = max(block, f.size)
	}
	wide := 0
	for _, f := range o.formats {
		wide = max(wide, block/f.size*(f.field+1))
	}
	var prev []byte
	marked := false
	for off := 0; off < len(data); off += o.width {
		row := data[off:min(off+o.width, len(data))]
		if !o.all && len(row) == o.width && bytes.Equal(prev, row) {
			if !marked {
				_, _ = io.WriteString(w, "*\n")
			}
			marked = true
			continue
		}
		prev, marked = row, false
		for i, f := range o.formats {
			var line strings.Builder
			head := o.address(o.skip + int64(off))
			if i > 0 {
				head = strings.Repeat(" ", len(head))
			}
			line.WriteString(head)
			per := block / f.size
			pad := wide - per*(f.field+1)
			for k := 0; k*f.size < o.width; k++ {
				// The spare room of a block is spread over its values.
				n := k % per
				space := 1 + f.field + pad*(per-n)/per - pad*(per-n-1)/per
				if k*f.size >= len(row) {
					if f.text {
						line.WriteString(strings.Repeat(" ", space))
					}
					continue
				}
				value := make([]byte, f.size)
				copy(value, row[k*f.size:])
				fmt.Fprintf(&line, "%*s", space, o.show(f, value))
			}
			if f.text {
				line.WriteString("  >")
				for _, b := range row {
					if b < 0x20 || b > 0x7e {
						b = '.'
					}
					line.WriteByte(b)
				}
				line.WriteByte('<')
			}
			line.WriteByte('\n')
			_, _ = io.WriteString(w, line.String())
		}
	}
	if o.addr != 'n' {
		_, _ = fmt.Fprintln(w, o.address(o.skip+int64(len(data))))
	}
}

func (o *options) show(f format, b []byte) string {
	var u uint64
	switch f.size {
	case 1:
		u = uint64(b[0])
	case 2:
		u = uint64(o.order.Uint16(b))
	case 4:
		u = uint64(o.order.Uint32(b))
	case 8:
		u = o.order.Uint64(b)
	}
	switch f.kind {
	case 'a':
		return asciiName(b[0] & 0x7f)
	case 'c':
		return charRepr(b[0])
	case 'd':
		drop := 64 - 8*f.size
		return strconv.FormatInt(int64(u<<drop)>>drop, 10)
	case 'u':
		return strconv.FormatUint(u, 10)
	case 'o':
		return fmt.Sprintf("%0*o", (8*f.size+2)/3, u)
	case 'f':
		if f.size == 4 {
			return strconv.FormatFloat(float64(math.Float32frombits(uint32(u))), 'g', -1, 32)
		}
		return strconv.FormatFloat(math.Float64frombits(u), 'g', -1, 64)
	}
	return fmt.Sprintf("%0*x", 2*f.size, u)
}

func charRepr(b byte) string {
	if i := strings.IndexByte("\x00\a\b\t\n\v\f\r", b); i >= 0 {
		return `\` + "0abtnvfr"[i:i+1]
	}
	if b >= 0x20 && b < 0x7f {
		return string(rune(b))
	}
	return fmt.Sprintf("%03o", b)
}

func asciiName(b byte) string {
	names := []string{"nul", "soh", "stx", "etx", "eot", "enq", "ack", "bel",
		"bs", "ht", "nl", "vt", "ff", "cr", "so", "si",
		"dle", "dc1", "dc2", "dc3", "dc4", "nak", "syn", "etb",
		"can", "em", "sub", "esc", "fs", "gs", "rs", "us", "sp"}
	switch {
	case int(b) < len(names):
		return names[b]
	case b == 127:
		return "del"
	}
	return string(rune(b))
}

func init() { command.RegisterBuiltin(New()) }
