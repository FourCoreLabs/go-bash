package grep

import (
	"fmt"
	"regexp"
	stdstrings "strings"
)

// breToRE2 rewrites a GNU basic regular expression into RE2 syntax.
//
// The GNU escaped operators become their RE2 forms:
//
//	\|  -> |       alternation
//	\( \) -> ( )   grouping
//	\{n,m\} -> {n,m}  interval (also \{n\}, \{n,\}, \{,m\})
//	\+  -> +       one or more
//	\?  -> ?       zero or one
//
// \< and \> become \b. The bare forms (`|`, `(`, `)`, `{`, `+`, `?`) are
// literal when strict is set, as GNU has them, and keep their RE2 meaning
// otherwise; see basicPattern for which reading grep uses. Other escapes are
// copied as a pair, which keeps `\\` a literal backslash and leaves `\.`,
// `\[`, `\w` and friends alone.
//
// Bracket expressions are copied verbatim: an escape inside `[...]`
// is never translated. RE2 still reads `\` inside brackets as an
// escape (POSIX makes it literal); that is kept so `[\d]` or `[^\]]`
// mean what they meant before.
//
// Where an escaped operator has nothing to repeat (start of the pattern or of
// a group/alternative), `\+`, `\?` and `\{` stay literal, as GNU does.
// A `\{` that does not open a well-formed interval also stays literal.
func breToRE2(p string, strict bool) string {
	var b stdstrings.Builder
	b.Grow(len(p))
	atStart := true // no atom yet that an operator could repeat
	for i := 0; i < len(p); {
		ch := p[i]
		switch {
		case ch == '[':
			end := bracketEnd(p, i)
			b.WriteString(p[i:end])
			i = end
			atStart = false
		case ch == '\\' && i+1 < len(p):
			next := p[i+1]
			i += 2
			switch next {
			case '|', '(':
				b.WriteByte(next)
				atStart = true
			case ')':
				b.WriteByte(next)
				atStart = false
			case '+', '?':
				if atStart {
					b.WriteByte('\\')
				}
				b.WriteByte(next)
				atStart = false
			case '{':
				if body, n, ok := interval(p[i:]); ok && !atStart {
					b.WriteString("{" + body + "}")
					i += n
				} else {
					b.WriteString(`\{`)
				}
				atStart = false
			case '<', '>':
				b.WriteString(`\b`)
			default:
				b.WriteByte('\\')
				b.WriteByte(next)
				atStart = false
			}
		case strict && stdstrings.IndexByte("|(){+?", ch) >= 0:
			b.WriteByte('\\')
			b.WriteByte(ch)
			i++
			atStart = false
		case ch == '|' || ch == '(':
			b.WriteByte(ch)
			i++
			atStart = true
		case ch == '^' && atStart:
			b.WriteByte(ch)
			i++
		default:
			b.WriteByte(ch)
			i++
			atStart = false
		}
	}
	return b.String()
}

// basicPattern compiles a basic-mode pattern to RE2.
//
// Bare operators are ambiguous in practice: GNU makes them literal, yet
// `grep 'a|b'` is often written for "a or b". A search that silently misses is
// the worse error, so a pattern with bare operators matches under either
// reading: 'exec(cmd)' finds "exec(cmd)" and 'a|b' finds a or b.
//
// Only the literal reading is used when the operator one is not a sensible
// regular expression: it doesn't compile ('Invoke('), or a `|` has nothing or
// only blanks beside it. '^|' and ' | ' are table borders; read as
// alternation they match nearly every line.
func basicPattern(p string) string {
	loose, strict := breToRE2(p, false), breToRE2(p, true)
	if loose == strict {
		return loose
	}
	if _, err := regexp.Compile(loose); err != nil || blankAlternative(p) {
		return strict
	}
	return "(?:" + strict + "|" + loose + ")"
}

func blankAlternative(p string) bool {
	start, blank := 0, false
	branch := func(end int) {
		blank = blank || stdstrings.Trim(p[start:end], "^$ \t") == ""
	}
	alternatives := 1
	for i := 0; i < len(p); i++ {
		switch p[i] {
		case '[':
			i = bracketEnd(p, i) - 1
		case '\\':
			i++
		case '|':
			alternatives++
			branch(i)
			start = i + 1
			if i > 0 && i+1 < len(p) && p[i-1] == ' ' && p[i+1] == ' ' {
				return true
			}
		}
	}
	branch(len(p))
	return alternatives > 1 && blank
}

// wordAnchors turns GNU's \< and \> into \b. RE2 reads them as literal angle
// brackets, which silently match nothing.
func wordAnchors(p string) string {
	if !stdstrings.Contains(p, `\<`) && !stdstrings.Contains(p, `\>`) {
		return p
	}
	var b stdstrings.Builder
	for i := 0; i < len(p); i++ {
		if p[i] == '[' {
			end := bracketEnd(p, i)
			b.WriteString(p[i:end])
			i = end - 1
			continue
		}
		if p[i] == '\\' && i+1 < len(p) {
			i++
			if p[i] == '<' || p[i] == '>' {
				b.WriteString(`\b`)
				continue
			}
			b.WriteByte('\\')
		}
		b.WriteByte(p[i])
	}
	return b.String()
}

const (
	matchGroupName = "gobash_match"
	matchGroup     = "(?P<" + matchGroupName + ">"
)

// keepOut implements Perl's \K, which leaves the text before it out of the
// match, by capturing what follows it. RE2 has no \K.
func keepOut(p string) (string, error) {
	at, depth, alternation := -1, 0, false
	for i := 0; i < len(p); i++ {
		switch p[i] {
		case '[':
			i = bracketEnd(p, i) - 1
		case '(':
			depth++
		case ')':
			depth--
		case '|':
			alternation = alternation || depth == 0
		case '\\':
			if i+1 < len(p) && p[i+1] == 'K' {
				if at >= 0 || depth > 0 {
					return "", fmt.Errorf(`\K is supported once, outside groups`)
				}
				at = i
			}
			i++
		}
	}
	if at < 0 {
		return p, nil
	}
	if alternation {
		return "", fmt.Errorf(`\K with a top-level | is not supported; put the alternatives in a group`)
	}
	return p[:at] + matchGroup + p[at+2:] + ")", nil
}

// bracketEnd returns the index just past the bracket expression that
// starts at p[i] == '['. It finds the closing `]` the way RE2 does
// (leading `]` is literal, `\x` is a pair, `[:name:]` is skipped). An
// unterminated bracket runs to the end so RE2 reports the error.
func bracketEnd(p string, i int) int {
	j := i + 1
	if j < len(p) && p[j] == '^' {
		j++
	}
	if j < len(p) && p[j] == ']' {
		j++
	}
	for j < len(p) {
		switch {
		case p[j] == '\\' && j+1 < len(p):
			j += 2
		case p[j] == '[' && j+1 < len(p) && p[j+1] == ':':
			if k := stdstrings.Index(p[j+2:], ":]"); k >= 0 {
				j += 2 + k + 2
			} else {
				j++
			}
		case p[j] == ']':
			return j + 1
		default:
			j++
		}
	}
	return len(p)
}

// interval parses the body of `\{...\}` from s (which starts just past
// `\{`). It returns the RE2 interval body, the bytes consumed including
// the closing `\}`, and whether s held a well-formed interval.
func interval(s string) (body string, n int, ok bool) {
	j := 0
	for j < len(s) && s[j] >= '0' && s[j] <= '9' {
		j++
	}
	lo := s[:j]
	hi, comma := "", false
	if j < len(s) && s[j] == ',' {
		comma = true
		j++
		k := j
		for j < len(s) && s[j] >= '0' && s[j] <= '9' {
			j++
		}
		hi = s[k:j]
	}
	if j+1 >= len(s) || s[j] != '\\' || s[j+1] != '}' {
		return "", 0, false
	}
	if lo == "" && hi == "" {
		return "", 0, false
	}
	if lo == "" {
		lo = "0" // \{,m\} is GNU for {0,m}; RE2 reads {,m} as literal
	}
	body = lo
	if comma {
		body += "," + hi
	}
	return body, j + 2, true
}
