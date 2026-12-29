package builtinutil

import (
	"bytes"
	"regexp"
	"regexp/syntax"
	"strings"
	"unicode/utf8"
)

// Prefilter returns a cheap test that is false only for lines re cannot match.
// Go's regexp walks every byte of every line for an alternation or a leading
// ".{0,60}", which takes minutes on a large file; looking for the words a match
// must contain takes seconds.
func Prefilter(re *regexp.Regexp) func(line string) bool {
	all := func(string) bool { return true }
	tree, err := syntax.Parse(re.String(), syntax.Perl)
	if err != nil {
		return all
	}
	words, fold := required(tree)
	if len(words) == 0 {
		return all
	}
	return func(line string) bool {
		if fold {
			// Outside ASCII, letters can have a third form: K also folds to U+212A.
			if !isASCII(line) {
				return true
			}
			line = strings.ToLower(line)
		}
		for _, w := range words {
			if strings.Contains(line, w) {
				return true
			}
		}
		return false
	}
}

// PrefilterFile is Prefilter for a whole file: false only when re matches in
// none of its lines. Most files of a tree are ruled out this way, before they
// are taken apart into lines.
func PrefilterFile(re *regexp.Regexp) func(data []byte) bool {
	tree, err := syntax.Parse(re.String(), syntax.Perl)
	if err != nil {
		return func([]byte) bool { return true }
	}
	return AnyWord(required(tree))
}

// AnyWord returns a test that is false only for data that holds none of the
// words. With fold the words are lower case and stand for any case. Without
// words, or with one that is no plain ASCII, it rules nothing out with fold.
func AnyWord(words []string, fold bool) func(data []byte) bool {
	if len(words) == 0 || fold && !isASCII(strings.Join(words, "")) {
		return func([]byte) bool { return true }
	}
	find := make([][]byte, len(words))
	for i, w := range words {
		find[i] = []byte(w)
	}
	return func(data []byte) bool {
		if fold {
			// The two letters outside ASCII that fold into it: the Kelvin sign and the long s.
			if bytes.Contains(data, []byte("\u212a")) || bytes.Contains(data, []byte("\u017f")) {
				return true
			}
			low := make([]byte, len(data))
			for i, b := range data {
				if 'A' <= b && b <= 'Z' {
					b += 'a' - 'A'
				}
				low[i] = b
			}
			data = low
		}
		for _, w := range find {
			if bytes.Contains(data, w) {
				return true
			}
		}
		return false
	}
}

// required returns words of which every match contains at least one, or none
// when there is no such set. With fold they are lower case ASCII, and stand for
// any case.
func required(re *syntax.Regexp) (words []string, fold bool) {
	switch re.Op {
	case syntax.OpLiteral:
		w := string(re.Rune)
		// In a pattern U+FFFD also matches a byte that is not UTF-8.
		if strings.ContainsRune(w, utf8.RuneError) {
			return nil, false
		}
		if re.Flags&syntax.FoldCase == 0 {
			return []string{w}, false
		}
		if !isASCII(w) {
			return nil, false
		}
		return []string{strings.ToLower(w)}, true
	case syntax.OpCapture, syntax.OpPlus:
		return required(re.Sub[0])
	case syntax.OpRepeat:
		if re.Min > 0 {
			return required(re.Sub[0])
		}
	case syntax.OpConcat:
		// Any part will do; the one whose shortest word is longest rules out most.
		best := 0
		for _, sub := range re.Sub {
			if w, f := required(sub); len(w) > 0 && shortest(w) > best {
				words, fold, best = w, f, shortest(w)
			}
		}
		return words, fold
	case syntax.OpAlternate:
		for i, sub := range re.Sub {
			w, f := required(sub)
			if len(w) == 0 || i > 0 && f != fold {
				return nil, false
			}
			words, fold = append(words, w...), f
		}
		return words, fold
	}
	return nil, false
}

func shortest(words []string) int {
	n := len(words[0])
	for _, w := range words[1:] {
		n = min(n, len(w))
	}
	return n
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}
