// Package date implements the `date` built-in.
//
// Usage:
//
//	date [OPTIONS] [+FORMAT]
//
// Options:
//
//	-u, --utc          force UTC (default; date defaults to UTC
//	                   unless $TZ is set in the environment)
//	-d, --date=STRING  parse STRING as the source time (absolute
//	                   date, @SECONDS, and GNU relative items such
//	                   as "72 hours ago" or "2026-01-10 -3 days")
//	-r, --reference=FILE  use FILE's modification time
//	-R, --rfc-2822     output RFC 2822 / RFC 822 date format
//	-I[FMT]            output ISO 8601 (FMT in date/hours/minutes/seconds/ns)
//	--help             show this help and exit
//
// FORMAT is a strftime-style string (most %-conversions supported);
// Wave G for the supported subset.
//
// All file I/O routes through Context.FS; stdout via Context.Stdout.
package date

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/FourCoreLabs/go-bash/command"
	"github.com/FourCoreLabs/go-bash/internal/builtinutil"
)

const usage = "date [-uR] [-d STRING] [-r FILE] [+FORMAT]"

const helpText = `Usage: date [OPTIONS] [+FORMAT]
Display the current time in the given FORMAT, or set the system date.

Options:
  -u, --utc                force UTC (default unless $TZ is set)
  -d, --date=STRING        parse STRING as the source time
  -r, --reference=FILE     use FILE's modification time
  -R, --rfc-2822           output RFC 2822 format
  -I[FMT]                  output ISO 8601 (FMT=date|hours|minutes|seconds|ns)
      --help               show this help and exit

STRING is now, today, yesterday, tomorrow, @SECONDS, or a date or
date-time (2026-01-10, 2026-01-10 12:00:00, 2026-01-10T00:00:00Z,
RFC 2822, ...), optionally followed by relative items:
  [+|-]N UNIT [ago]        e.g. -72 hours, 3 days ago, +1 week -2 days
  next|last|this UNIT      e.g. next week, last month
  UNIT                     one UNIT, e.g. hour ago, day
UNIT is second, sec, minute, min, hour, day, week, fortnight, month or
year (plurals accepted). "ago" negates the item just before it.
Not supported: day names (monday, next friday), and a signed item
right after a time with no zone (write 2026-01-10T12:00:00Z -3 days).
Examples: date -u -d '72 hours ago' +%Y-%m-%dT%H:%M:%SZ
          date -d '2026-01-10 -3 days' +%F
`

// New returns the date command.
func New() command.Command { return command.Define("date", run) }

func run(_ context.Context, args []string, c *command.Context) command.Result {
	forceUTC := false
	var dateStr string
	dateSet := false
	var refFile string
	refSet := false
	mode := "default" // default | rfc | iso
	var isoFmt string
	var format string

	i := 1
	for ; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--help":
			builtinutil.PrintHelp(c.Stdout, helpText)
			return command.Result{ExitCode: 0}
		case a == "--":
			i++
			goto done
		case a == "-u" || a == "--utc":
			forceUTC = true
		case a == "-R" || a == "--rfc-2822" || a == "--rfc-email":
			mode = "rfc"
		case a == "-I":
			mode = "iso"
			isoFmt = "date"
		case strings.HasPrefix(a, "-I") && len(a) > 2:
			mode = "iso"
			isoFmt = a[2:]
		case strings.HasPrefix(a, "--iso-8601"):
			mode = "iso"
			isoFmt = "date"
			if idx := strings.IndexByte(a, '='); idx >= 0 {
				isoFmt = a[idx+1:]
			}
		case a == "-d" || a == "--date":
			if i+1 >= len(args) {
				return builtinutil.UsageError(c.Stderr, usage)
			}
			i++
			dateStr = args[i]
			dateSet = true
		case strings.HasPrefix(a, "--date="):
			dateStr = strings.TrimPrefix(a, "--date=")
			dateSet = true
		case a == "-r" || a == "--reference":
			if i+1 >= len(args) {
				return builtinutil.UsageError(c.Stderr, usage)
			}
			i++
			refFile = args[i]
			refSet = true
		case strings.HasPrefix(a, "--reference="):
			refFile = strings.TrimPrefix(a, "--reference=")
			refSet = true
		case strings.HasPrefix(a, "+"):
			format = a[1:]
			i++
			goto done
		case strings.HasPrefix(a, "-") && len(a) > 1:
			return builtinutil.UsageError(c.Stderr, usage)
		default:
			goto done
		}
	}
done:
	// Extra positional operands after + or -- form: ignore (real date
	// would treat unknown positionals as an error, but Wave G keeps
	// the surface minimal).
	_ = args[i:]

	// Determine the timezone. The spec: defaults to UTC unless $TZ is
	// set; -u forces UTC. Relative calendar items (days, months,
	// years) with no absolute date are applied in this zone, as GNU
	// applies them in local time.
	loc := time.UTC
	if !forceUTC {
		if tz := c.Env["TZ"]; tz != "" {
			if l, err := time.LoadLocation(tz); err == nil {
				loc = l
			}
		}
	}

	// Resolve the source time.
	var t time.Time
	switch {
	case refSet:
		if c.FS == nil {
			return builtinutil.Errorf(c.Stderr, "date", 1, "no filesystem")
		}
		path := builtinutil.ResolvePath(c.Cwd, refFile)
		fi, err := c.FS.Stat(path)
		if err != nil {
			return builtinutil.Errorf(c.Stderr, "date", 1, "%v", err)
		}
		t = fi.ModTime()
	case dateSet:
		parsed, err := parseDateString(dateStr, time.Now(), loc)
		if err != nil {
			return builtinutil.Errorf(c.Stderr, "date", 1, "invalid date %q", dateStr)
		}
		t = parsed
	default:
		t = time.Now()
	}

	t = t.In(loc)

	var out string
	switch mode {
	case "rfc":
		// "Mon, 02 Jan 2006 15:04:05 -0700"
		out = t.Format(time.RFC1123Z)
	case "iso":
		out = isoFormat(t, isoFmt)
		if out == "" {
			return builtinutil.Errorf(c.Stderr, "date", 1, "invalid -I argument %q", isoFmt)
		}
	default:
		if format == "" {
			// GNU date default: "Wed Jun 18 13:30:00 UTC 2026"
			out = t.Format("Mon Jan  2 15:04:05 MST 2006")
		} else {
			out = strftime(format, t)
		}
	}
	if c.Stdout != nil {
		_, _ = fmt.Fprintln(c.Stdout, out)
	}
	return command.Result{ExitCode: 0}
}

// dateLayouts are the absolute forms -d accepts, tried in order.
// bareTime marks a layout ending in a time of day with no zone: GNU
// reads a signed number right after it as a zone offset. endsYear
// marks a layout ending in a year: GNU joins a signed item right after
// a year (or a zone name) to it, so an "ago" after that item is a
// syntax error.
type dateLayout struct {
	layout   string
	bareTime bool
	endsYear bool
}

var dateLayouts = []dateLayout{
	{time.RFC3339Nano, false, false},
	{time.RFC3339, false, false},
	{"2006-01-02 15:04:05", true, false},
	{"2006-01-02T15:04:05", true, false},
	{"2006-01-02", false, false},
	{time.RFC1123Z, false, false},
	{time.RFC1123, false, false},
	{time.RFC822Z, false, false},
	{time.RFC822, false, false},
	{time.UnixDate, false, true},
	{"Jan 2 15:04:05 2006", false, true},
	{"Jan 2 2006", false, true},
}

// parseAbsolute parses s with the first matching layout.
func parseAbsolute(s string) (time.Time, dateLayout, bool) {
	for _, l := range dateLayouts {
		if t, err := time.Parse(l.layout, s); err == nil {
			return t, l, true
		}
	}
	return time.Time{}, dateLayout{}, false
}

// parseDateString parses a -d STRING. now is the current time (a
// parameter so tests can fix it); loc ($TZ, or UTC) is the zone
// relative calendar items are applied in when there is no absolute
// date, as GNU uses local time then. Accepted:
//   - "now", "today"
//   - "@<unix_seconds>" (possibly fractional), with nothing after it
//   - an absolute date or date-time from dateLayouts
//   - GNU relative items (see applyRelative), alone (relative to now)
//     or after an absolute date or date-time
//
// Anything else is an error, so a script never gets a silently wrong
// time.
func parseDateString(s string, now time.Time, loc *time.Location) (time.Time, error) {
	s = strings.TrimSpace(s)
	switch strings.ToLower(s) {
	case "now", "today":
		return now, nil
	}
	if strings.HasPrefix(s, "@") {
		raw := s[1:]
		f, err := strconv.ParseFloat(raw, 64)
		if err != nil {
			return time.Time{}, err
		}
		sec := int64(f)
		nsec := int64((f - float64(sec)) * 1e9)
		return time.Unix(sec, nsec).UTC(), nil
	}
	if t, _, ok := parseAbsolute(s); ok {
		return t, nil
	}

	// An absolute prefix followed by relative items: take the longest
	// whitespace-delimited prefix that parses as an absolute date.
	for end := len(s) - 1; end > 0; end-- {
		if !isSpace(s[end]) || isSpace(s[end-1]) {
			continue
		}
		prefix := s[:end]
		base, l, ok := parseAbsolute(prefix)
		if !ok {
			continue
		}
		toks, err := lexRelative(s[end:])
		if err != nil {
			return time.Time{}, err
		}
		if l.bareTime && len(toks) > 0 && toks[0].signed {
			// GNU reads "12:00:00 -3 days" as zone -03 plus one day.
			// Refuse it rather than return a time nobody meant.
			return time.Time{}, fmt.Errorf("signed number after a time of day: %q", s)
		}
		if (l.endsYear || isLetter(prefix[len(prefix)-1])) && len(toks) >= 3 &&
			toks[0].signed && (toks[2].word == "ago" || toks[2].word == "hence") {
			// GNU rejects "...Z -3 days ago" and "Jan 10 2026 -3 days
			// ago": the signed item binds to the zone name or year.
			return time.Time{}, fmt.Errorf("%q after a signed item that follows a zone or year: %q", toks[2].word, s)
		}
		// GNU does the calendar math in the zone the date was written
		// in (a fixed offset), not in $TZ. A date with no zone is read
		// as UTC here, so its math runs in UTC.
		_, off := base.Zone()
		return applyRelative(base, toks, time.FixedZone("", off))
	}

	toks, err := lexRelative(s)
	if err != nil {
		return time.Time{}, err
	}
	if len(toks) == 0 {
		// "", "-" and "+" (GNU: midnight today) were always errors here.
		return time.Time{}, fmt.Errorf("empty date")
	}
	return applyRelative(now, toks, loc)
}

func isSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\v' || c == '\f'
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

func isLetter(c byte) bool { return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') }

// relToken is one lexed relative-item token: a number or a word.
type relToken struct {
	word   string // lower-cased; empty for a number
	num    int64
	signed bool // number written with a + or - sign
}

// lexRelative splits s the way GNU's date lexer does: a + or - sign
// (optionally followed by blanks) before digits makes a signed number,
// a sign not followed by digits is dropped, digits make a number and
// letters make a word. Any other character is an error.
func lexRelative(s string) ([]relToken, error) {
	var toks []relToken
	for i := 0; i < len(s); {
		c := s[i]
		switch {
		case isSpace(c):
			i++
		case c == '+' || c == '-':
			j := i + 1
			for j < len(s) && isSpace(s[j]) {
				j++
			}
			if j >= len(s) || !isDigit(s[j]) {
				i++ // GNU skips a sign with no number after it
				continue
			}
			k := j
			for k < len(s) && isDigit(s[k]) {
				k++
			}
			n, err := strconv.ParseInt(s[j:k], 10, 64)
			if err != nil {
				return nil, err
			}
			if c == '-' {
				n = -n
			}
			toks = append(toks, relToken{num: n, signed: true})
			i = k
		case isDigit(c):
			k := i
			for k < len(s) && isDigit(s[k]) {
				k++
			}
			n, err := strconv.ParseInt(s[i:k], 10, 64)
			if err != nil {
				return nil, err
			}
			toks = append(toks, relToken{num: n})
			i = k
		case isLetter(c):
			k := i
			for k < len(s) && isLetter(s[k]) {
				k++
			}
			toks = append(toks, relToken{word: strings.ToLower(s[i:k])})
			i = k
		default:
			return nil, fmt.Errorf("unexpected %q in date", c)
		}
	}
	return toks, nil
}

// Fields a relative unit adds to.
const (
	relYears = iota
	relMonths
	relDays
	relSeconds
)

// relUnit is a relative time unit: mult of field per unit.
type relUnit struct {
	field int
	mult  int64
}

var relUnits = map[string]relUnit{
	"year":      {relYears, 1},
	"month":     {relMonths, 1},
	"fortnight": {relDays, 14},
	"week":      {relDays, 7},
	"day":       {relDays, 1},
	"hour":      {relSeconds, 3600},
	"minute":    {relSeconds, 60},
	"min":       {relSeconds, 60},
	"second":    {relSeconds, 1},
	"sec":       {relSeconds, 1},
}

// lookupUnit matches a unit word, singular or with one trailing "s".
func lookupUnit(w string) (relUnit, bool) {
	if u, ok := relUnits[w]; ok {
		return u, true
	}
	if strings.HasSuffix(w, "s") {
		u, ok := relUnits[strings.TrimSuffix(w, "s")]
		return u, ok
	}
	return relUnit{}, false
}

// applyRelative parses GNU relative items from toks and applies them
// to base:
//   - [+|-]N UNIT, N UNIT, UNIT (meaning 1 UNIT)
//   - next|last|this UNIT (+1, -1, 0)
//   - any of the above followed by "ago" (negates that item only) or
//     "hence" (no change)
//   - now, today (no change), yesterday (-1 day), tomorrow (+1 day)
//
// As in GNU, all year, month and day amounts are summed and applied
// at once in loc (an overflowing day rolls into the next month, so
// 2026-03-31 -1 month is 2026-03-03), then the hours, minutes and
// seconds are added as elapsed time. Day-of-week names, bare numbers
// and every other word are errors.
func applyRelative(base time.Time, toks []relToken, loc *time.Location) (time.Time, error) {
	errRange := fmt.Errorf("date value out of range")
	var sum [4]int64 // indexed by relYears..relSeconds
	for i := 0; i < len(toks); {
		tok := toks[i]
		i++
		var n int64
		var u relUnit
		switch tok.word {
		case "":
			unit, ok := relUnit{}, false
			if i < len(toks) {
				unit, ok = lookupUnit(toks[i].word)
			}
			if !ok {
				return time.Time{}, fmt.Errorf("number without a unit")
			}
			n, u = tok.num, unit
			i++
		case "now", "today":
			continue
		case "yesterday", "tomorrow":
			d := int64(1)
			if tok.word == "yesterday" {
				d = -1
			}
			v, ok := addInt64(sum[relDays], d)
			if !ok {
				return time.Time{}, errRange
			}
			sum[relDays] = v
			continue
		case "next", "last", "this":
			unit, ok := relUnit{}, false
			if i < len(toks) {
				unit, ok = lookupUnit(toks[i].word)
			}
			if !ok {
				return time.Time{}, fmt.Errorf("%q without a unit", tok.word)
			}
			n, u = map[string]int64{"next": 1, "last": -1, "this": 0}[tok.word], unit
			i++
		default:
			unit, ok := lookupUnit(tok.word)
			if !ok {
				return time.Time{}, fmt.Errorf("unknown word %q", tok.word)
			}
			n, u = 1, unit
		}
		if i < len(toks) && (toks[i].word == "ago" || toks[i].word == "hence") {
			if toks[i].word == "ago" {
				n = -n
			}
			i++
		}
		v, ok := mulInt64(n, u.mult)
		if ok {
			v, ok = addInt64(sum[u.field], v)
		}
		if !ok {
			return time.Time{}, errRange
		}
		sum[u.field] = v
	}

	t := base.In(loc)
	if sum[relYears] != 0 || sum[relMonths] != 0 || sum[relDays] != 0 {
		// GNU adds to the int fields of a struct tm; stay inside the
		// same range so a huge value is an error, not a wrap.
		if !fitsInt32(int64(t.Year())-1900+sum[relYears]) ||
			!fitsInt32(int64(t.Month())-1+sum[relMonths]) ||
			!fitsInt32(int64(t.Day())+sum[relDays]) {
			return time.Time{}, errRange
		}
		t = time.Date(t.Year()+int(sum[relYears]), t.Month()+time.Month(sum[relMonths]),
			t.Day()+int(sum[relDays]), t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), loc)
	}
	if sum[relSeconds] != 0 {
		secs, ok := addInt64(t.Unix(), sum[relSeconds])
		if !ok || secs > maxUnixSeconds || secs < -maxUnixSeconds {
			return time.Time{}, errRange
		}
		t = time.Unix(secs, int64(t.Nanosecond())).In(loc)
	}
	if !fitsInt32(int64(t.Year()) - 1900) {
		return time.Time{}, errRange
	}
	return t, nil
}

// maxUnixSeconds keeps time.Unix clear of its internal overflow; it is
// past any year a struct tm can hold anyway.
const maxUnixSeconds = int64(1) << 60

func fitsInt32(v int64) bool { return v >= math.MinInt32 && v <= math.MaxInt32 }

func addInt64(a, b int64) (int64, bool) {
	s := a + b
	if (b > 0 && s < a) || (b < 0 && s > a) {
		return 0, false
	}
	return s, true
}

func mulInt64(a, b int64) (int64, bool) {
	if a == 0 || b == 0 {
		return 0, true
	}
	if (a == -1 && b == math.MinInt64) || (b == -1 && a == math.MinInt64) {
		return 0, false
	}
	p := a * b
	if p/b != a {
		return 0, false
	}
	return p, true
}

// isoFormat builds an ISO 8601 string per the -I argument.
func isoFormat(t time.Time, fmtName string) string {
	switch fmtName {
	case "", "date":
		return t.Format("2006-01-02")
	case "hours", "hour", "h":
		return t.Format("2006-01-02T15-0700")
	case "minutes", "minute", "m":
		return t.Format("2006-01-02T15:04-0700")
	case "seconds", "second", "s":
		return t.Format("2006-01-02T15:04:05-0700")
	case "ns", "nanoseconds":
		return t.Format("2006-01-02T15:04:05.999999999-0700")
	}
	return ""
}

// strftime renders t according to the strftime format string.
// Unsupported conversions are emitted verbatim (`%X` → `%X`).
func strftime(format string, t time.Time) string {
	var b strings.Builder
	b.Grow(len(format))
	for i := 0; i < len(format); i++ {
		ch := format[i]
		if ch != '%' || i+1 >= len(format) {
			b.WriteByte(ch)
			continue
		}
		i++
		switch format[i] {
		case 'a':
			b.WriteString(t.Format("Mon"))
		case 'A':
			b.WriteString(t.Format("Monday"))
		case 'b', 'h':
			b.WriteString(t.Format("Jan"))
		case 'B':
			b.WriteString(t.Format("January"))
		case 'c':
			b.WriteString(t.Format("Mon Jan  2 15:04:05 2006"))
		case 'C':
			fmt.Fprintf(&b, "%02d", t.Year()/100)
		case 'd':
			fmt.Fprintf(&b, "%02d", t.Day())
		case 'D':
			b.WriteString(t.Format("01/02/06"))
		case 'e':
			fmt.Fprintf(&b, "%2d", t.Day())
		case 'F':
			b.WriteString(t.Format("2006-01-02"))
		case 'g':
			y, _ := t.ISOWeek()
			fmt.Fprintf(&b, "%02d", y%100)
		case 'G':
			y, _ := t.ISOWeek()
			fmt.Fprintf(&b, "%04d", y)
		case 'H':
			fmt.Fprintf(&b, "%02d", t.Hour())
		case 'I':
			h := t.Hour() % 12
			if h == 0 {
				h = 12
			}
			fmt.Fprintf(&b, "%02d", h)
		case 'j':
			fmt.Fprintf(&b, "%03d", t.YearDay())
		case 'k':
			fmt.Fprintf(&b, "%2d", t.Hour())
		case 'l':
			h := t.Hour() % 12
			if h == 0 {
				h = 12
			}
			fmt.Fprintf(&b, "%2d", h)
		case 'm':
			fmt.Fprintf(&b, "%02d", int(t.Month()))
		case 'M':
			fmt.Fprintf(&b, "%02d", t.Minute())
		case 'n':
			b.WriteByte('\n')
		case 'N':
			fmt.Fprintf(&b, "%09d", t.Nanosecond())
		case 'p':
			if t.Hour() < 12 {
				b.WriteString("AM")
			} else {
				b.WriteString("PM")
			}
		case 'P':
			if t.Hour() < 12 {
				b.WriteString("am")
			} else {
				b.WriteString("pm")
			}
		case 'r':
			b.WriteString(t.Format("03:04:05 PM"))
		case 'R':
			b.WriteString(t.Format("15:04"))
		case 's':
			fmt.Fprintf(&b, "%d", t.Unix())
		case 'S':
			fmt.Fprintf(&b, "%02d", t.Second())
		case 't':
			b.WriteByte('\t')
		case 'T':
			b.WriteString(t.Format("15:04:05"))
		case 'u':
			d := int(t.Weekday())
			if d == 0 {
				d = 7
			}
			fmt.Fprintf(&b, "%d", d)
		case 'U':
			fmt.Fprintf(&b, "%02d", weekOfYearSunday(t))
		case 'V':
			_, w := t.ISOWeek()
			fmt.Fprintf(&b, "%02d", w)
		case 'w':
			fmt.Fprintf(&b, "%d", int(t.Weekday()))
		case 'W':
			fmt.Fprintf(&b, "%02d", weekOfYearMonday(t))
		case 'x':
			b.WriteString(t.Format("01/02/06"))
		case 'X':
			b.WriteString(t.Format("15:04:05"))
		case 'y':
			fmt.Fprintf(&b, "%02d", t.Year()%100)
		case 'Y':
			fmt.Fprintf(&b, "%04d", t.Year())
		case 'z':
			b.WriteString(t.Format("-0700"))
		case 'Z':
			b.WriteString(t.Format("MST"))
		case '%':
			b.WriteByte('%')
		default:
			// Unknown conversion: emit verbatim.
			b.WriteByte('%')
			b.WriteByte(format[i])
		}
	}
	return b.String()
}

func weekOfYearSunday(t time.Time) int {
	yday := t.YearDay() - 1
	wday := int(t.Weekday())
	return (yday + 7 - wday) / 7
}

func weekOfYearMonday(t time.Time) int {
	yday := t.YearDay() - 1
	wday := int(t.Weekday())
	if wday == 0 {
		wday = 7
	}
	return (yday + 7 - (wday - 1)) / 7
}

func init() { command.RegisterBuiltin(New()) }
