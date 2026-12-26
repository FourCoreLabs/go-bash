package builtinutil

import (
	"io"
	"slices"
	"strings"

	"github.com/FourCoreLabs/go-bash/command"
)

// ExpandShortOptions rewrites getopt-style short options into the separate
// form the builtins parse: "-rnk2" becomes "-r -n -k 2" and "-n1" becomes
// "-n 1". valued lists the letters that take a value. A value given as the
// next argument is copied untouched, so "-e -x" keeps "-x" as the pattern.
//
// Long options, "-" and tokens with a digit where a letter belongs ("-20",
// "-1.5") pass through. Expansion stops at "--", and at the first operand when
// stopAtOperand is set (xargs and friends, whose operands are another
// command's arguments). longValued names the long options whose value is the
// next argument, which is copied untouched too. args[0] is the command name.
func ExpandShortOptions(args []string, valued string, stopAtOperand bool, longValued ...string) []string {
	out := make([]string, 0, len(args)+4)
	if len(args) > 0 {
		out = append(out, args[0])
	}
	for i := 1; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			return append(out, args[i:]...)
		}
		if len(a) < 2 || a[0] != '-' {
			if stopAtOperand {
				return append(out, args[i:]...)
			}
			out = append(out, a)
			continue
		}
		if a[1] == '-' || (a[1] >= '0' && a[1] <= '9' && strings.IndexByte(valued, a[1]) < 0) {
			out = append(out, a)
			if slices.Contains(longValued, a) && i+1 < len(args) {
				i++
				out = append(out, args[i])
			}
			continue
		}
		for j := 1; j < len(a); j++ {
			out = append(out, "-"+a[j:j+1])
			if strings.IndexByte(valued, a[j]) < 0 {
				continue
			}
			if j+1 < len(a) {
				out = append(out, a[j+1:])
			} else if i+1 < len(args) {
				i++
				out = append(out, args[i])
			}
			break
		}
	}
	return out
}

// UnknownOption is UsageError with the rejected option named, so the caller can
// drop or replace it instead of guessing which one failed.
func UnknownOption(stderr io.Writer, option, usage string) command.Result {
	name, _, _ := strings.Cut(usage, " ")
	_ = Errorf(stderr, name, 2, "unsupported option %s", option)
	return UsageError(stderr, usage)
}

// FieldDelimiter returns the delimiter a -t or -d value names. Callers often
// write '\t' where the shell needs $'\t'; taken literally the two characters
// match no line and the output looks valid, so it is read as the tab it means.
func FieldDelimiter(value string) string {
	switch value {
	case `\t`:
		return "\t"
	case `\0`:
		return "\x00"
	}
	return value
}
