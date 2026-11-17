package grep

import stdstrings "strings"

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
// Everything else passes through unchanged, so the bare forms (`|`,
// `(`, `)`, `{`, `+`, `?`) keep the RE2 meaning they have always had
// here instead of the strict-BRE literal one (see DECISIONS.md, "grep
// basic mode"). Other escapes are copied as a pair, which keeps `\\`
// a literal backslash and leaves `\.`, `\[`, `\w` and friends alone.
//
// Bracket expressions are copied verbatim: an escape inside `[...]`
// is never translated. RE2 still reads `\` inside brackets as an
// escape (POSIX makes it literal); that is kept so `[\d]` or `[^\]]`
// mean what they meant before.
//
// Where an operator has nothing to repeat (start of the pattern or of
// a group/alternative), `\+`, `\?` and `\{` stay literal, as GNU does.
// A `\{` that does not open a well-formed interval also stays literal.
func breToRE2(p string) string {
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
			default:
				b.WriteByte('\\')
				b.WriteByte(next)
				atStart = false
			}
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
