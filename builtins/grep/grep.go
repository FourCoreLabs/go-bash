// Package grep implements the `grep`, `egrep`, and `fgrep` built-ins.
// All three share a single implementation
// parameterized by the default regex mode (BRE, ERE, fixed).
//
// Flags: -E -F -G -i -v -n -c -l -L -H -h -r -R -w -x -o -A -B -C
// -e PAT -f FILE -q -s -a -m NUM -P --include --exclude --color.
//
// Multi-file output sorts filenames. Recursive output uses path/list
// order from the FS (filename-sorted at each directory level).
package grep

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"path"
	"regexp"
	"sort"
	stdstrings "strings"

	"github.com/FourCoreLabs/go-bash/command"
	"github.com/FourCoreLabs/go-bash/internal/builtinutil"
)

const usage = "grep [OPTIONS] PATTERN [FILE...]"
const helpText = `Usage: grep [OPTION]... PATTERNS [FILE]...
Search for PATTERNS in each FILE.

  -E, --extended-regexp    PATTERNS are extended regular expressions
  -F, --fixed-strings      PATTERNS are fixed strings
  -P, --perl-regexp        PATTERNS are RE2 regular expressions with \K;
                           lookaround and backreferences are not supported
  -i, --ignore-case        ignore case distinctions
  -v, --invert-match       select non-matching lines
  -n, --line-number        print line number with output lines
  -b, --byte-offset        print where in the file each output line, or match with -o, starts
  -c, --count              print only a count of matching lines per FILE
  -l, --files-with-matches print only names of FILEs with matches
  -L, --files-without-match print only names of FILEs without matches
  -H, --with-filename      print file name with output lines
  -h, --no-filename        suppress the file name prefix
  -r, -R, --recursive      recurse into directories
  -w, --word-regexp        match only whole words
  -x, --line-regexp        match only whole lines
  -o, --only-matching      print only the matching parts of lines
  -m NUM, --max-count=NUM  stop after NUM selected lines of each FILE
  -A NUM, --after-context  print NUM lines of trailing context
  -B NUM, --before-context print NUM lines of leading context
  -C NUM, --context        print NUM lines of context
  -e PATTERN               use PATTERN as the pattern (may repeat)
  -f FILE                  read patterns from FILE
  -q, --quiet              suppress all normal output
  -s, --no-messages        suppress error messages
  -a, --text               no-op (files are always searched as text)
  -I                       skip binary files
      --include=GLOB       search only files matching GLOB
      --exclude=GLOB       skip files matching GLOB
      --exclude-dir=GLOB   do not enter folders matching GLOB
      --color[=WHEN]       no-op (sandbox has no TTY)`

// Mode is the default regex mode for a grep variant.
type Mode int

const (
	// ModeBasic — BRE. Go has no BRE engine, so breToRE2 rewrites the
	// GNU escaped operators (`\|`, `\(` `\)`, `\{n,m\}`, `\+`, `\?`)
	// to their RE2 forms and compiles with RE2. The bare forms (`|`,
	// `(`, `+`, ...) keep their RE2 (ERE) meaning rather than the
	// strict-BRE literal one alone; see DECISIONS.md "grep basic mode".
	ModeBasic Mode = iota
	// ModeExtended — ERE, the Go regexp/syntax.Perl flavor minus
	// PCRE extensions. Same engine as ModeBasic in practice.
	ModeExtended
	// ModeFixed — literal substring matching. Patterns are NEVER
	// compiled as regex; `-i` lowercases both sides.
	ModeFixed
	// ModePerl — RE2 plus \K.
	ModePerl
)

type opts struct {
	ctx               context.Context // ends the search
	mode              Mode
	ignoreCase        bool
	invert            bool
	lineNumber        bool
	byteOffset        bool
	countOnly         bool
	filesWithMatch    bool
	filesWithoutMatch bool
	withFilename      bool
	withFilenameSet   bool
	noFilename        bool
	recursive         bool
	wordRegexp        bool
	lineRegexp        bool
	onlyMatching      bool
	quiet             bool
	noMessages        bool
	maxCount          int // 0 = no limit
	maxCountSet       bool
	after             int
	before            int
	patterns          []string
	includeGlob       []string
	excludeGlob       []string
	excludeDir        []string
	skipBinary        bool
}

// New returns the `grep` command (basic regex by default).
func New() command.Command { return command.Define("grep", runGrep) }

func runGrep(ctx context.Context, args []string, c *command.Context) command.Result {
	return RunContext(ctx, c, args, ModeBasic)
}

// Run is RunContext without a way to stop it: a search of a large tree then
// outlives the time limit of the script. Use RunContext.
func Run(c *command.Context, args []string, defaultMode Mode) command.Result {
	return RunContext(context.Background(), c, args, defaultMode)
}

// RunContext is the shared entrypoint for grep / egrep / fgrep. `defaultMode`
// controls how patterns are interpreted when neither -E nor -F is on
// the command line. The search ends when ctx does, with status 2.
func RunContext(ctx context.Context, c *command.Context, args []string, defaultMode Mode) command.Result {
	o := opts{ctx: ctx, mode: defaultMode}
	var files []string
	args = builtinutil.ExpandShortOptions(args, "ABCefm", false,
		"--after-context", "--before-context", "--context", "--regexp", "--file", "--max-count")
	i := 1
	for ; i < len(args); i++ {
		a := args[i]
		// --context=3 is --context 3.
		if name, value, ok := stdstrings.Cut(a, "="); ok && i > 0 {
			switch name {
			case "--after-context", "--before-context", "--context", "--max-count", "--file":
				args = append(append(append([]string{}, args[:i]...), name, value), args[i+1:]...)
				a = name
			}
		}
		switch {
		case a == "--help":
			builtinutil.PrintHelp(c.Stdout, helpText)
			return command.Result{ExitCode: 0}
		case a == "-E", a == "--extended-regexp":
			o.mode = ModeExtended
		case a == "-F", a == "--fixed-strings":
			o.mode = ModeFixed
		case a == "-P", a == "--perl-regexp":
			o.mode = ModePerl
		case a == "-m", a == "--max-count":
			if i+1 >= len(args) {
				return builtinutil.UsageError(c.Stderr, usage)
			}
			i++
			n, err := parseInt(args[i])
			if err != nil {
				return builtinutil.UsageError(c.Stderr, usage)
			}
			o.maxCount, o.maxCountSet = n, true
		case a == "-G", a == "--basic-regexp":
			o.mode = ModeBasic
		case a == "-i", a == "--ignore-case", a == "-y":
			o.ignoreCase = true
		case a == "-v", a == "--invert-match":
			o.invert = true
		case a == "-n", a == "--line-number":
			o.lineNumber = true
		case a == "-b", a == "--byte-offset":
			o.byteOffset = true
		case a == "-c", a == "--count":
			o.countOnly = true
		case a == "-l", a == "--files-with-matches":
			o.filesWithMatch = true
		case a == "-L", a == "--files-without-match":
			o.filesWithoutMatch = true
		case a == "-H", a == "--with-filename":
			o.withFilename = true
			o.withFilenameSet = true
		case a == "-h", a == "--no-filename":
			o.noFilename = true
			o.withFilenameSet = true
		case a == "-r", a == "-R", a == "--recursive":
			o.recursive = true
		case a == "-w", a == "--word-regexp":
			o.wordRegexp = true
		case a == "-x", a == "--line-regexp":
			o.lineRegexp = true
		case a == "-o", a == "--only-matching":
			o.onlyMatching = true
		case a == "-q", a == "--quiet", a == "--silent":
			o.quiet = true
		case a == "-s", a == "--no-messages":
			o.noMessages = true
		case a == "-a", a == "--text":
			// no-op: the sandbox searches every file as text
		case a == "-A", a == "--after-context":
			if i+1 >= len(args) {
				return builtinutil.UsageError(c.Stderr, usage)
			}
			i++
			n, err := parseInt(args[i])
			if err != nil {
				return builtinutil.UsageError(c.Stderr, usage)
			}
			o.after = n
		case a == "-B", a == "--before-context":
			if i+1 >= len(args) {
				return builtinutil.UsageError(c.Stderr, usage)
			}
			i++
			n, err := parseInt(args[i])
			if err != nil {
				return builtinutil.UsageError(c.Stderr, usage)
			}
			o.before = n
		case a == "-C", a == "--context":
			if i+1 >= len(args) {
				return builtinutil.UsageError(c.Stderr, usage)
			}
			i++
			n, err := parseInt(args[i])
			if err != nil {
				return builtinutil.UsageError(c.Stderr, usage)
			}
			o.before, o.after = n, n
		case a == "-e", a == "--regexp":
			if i+1 >= len(args) {
				return builtinutil.UsageError(c.Stderr, usage)
			}
			i++
			o.patterns = append(o.patterns, splitPatterns(args[i])...)
		case stdstrings.HasPrefix(a, "--regexp="):
			o.patterns = append(o.patterns, splitPatterns(a[len("--regexp="):])...)
		case a == "-f", a == "--file":
			if i+1 >= len(args) {
				return builtinutil.UsageError(c.Stderr, usage)
			}
			i++
			pats, err := readPatternFile(c, args[i])
			if err != nil {
				return builtinutil.Errorf(c.Stderr, "grep", 2, "%s: %v", args[i], err)
			}
			o.patterns = append(o.patterns, pats...)
		case stdstrings.HasPrefix(a, "--include="):
			o.includeGlob = append(o.includeGlob, a[len("--include="):])
		case stdstrings.HasPrefix(a, "--exclude="):
			o.excludeGlob = append(o.excludeGlob, a[len("--exclude="):])
		case stdstrings.HasPrefix(a, "--exclude-dir="):
			o.excludeDir = append(o.excludeDir, stdstrings.TrimSuffix(a[len("--exclude-dir="):], "/"))
		case a == "-I", a == "--binary-files=without-match":
			o.skipBinary = true
		case a == "--color", stdstrings.HasPrefix(a, "--color="), a == "--colour", stdstrings.HasPrefix(a, "--colour="):
			// no-op (sandbox: no TTY)
		case a == "--":
			i++
			files = append(files, args[i:]...)
			goto run
		case stdstrings.HasPrefix(a, "-") && isDigits(a[1:]):
			// Old-style -NUM context.
			n, _ := parseInt(a[1:])
			o.before, o.after = n, n
		case stdstrings.HasPrefix(a, "-") && a != "-":
			return builtinutil.UnknownOption(c.Stderr, a, usage)
		default:
			files = append(files, a)
		}
	}
run:
	if len(o.patterns) == 0 {
		if len(files) == 0 {
			return builtinutil.UsageError(c.Stderr, usage)
		}
		o.patterns = append(o.patterns, splitPatterns(files[0])...)
		files = files[1:]
	}

	matcher, err := buildMatcher(o)
	if err != nil {
		return builtinutil.Errorf(c.Stderr, "grep", 2, "%v", err)
	}

	if len(files) == 0 {
		if o.recursive {
			files = []string{"."}
		} else {
			files = []string{"-"}
		}
	}

	// Multi-file output sorts filenames.
	if len(files) > 1 {
		sorted := append([]string(nil), files...)
		sort.Strings(sorted)
		files = sorted
	}

	// Default with-filename behavior: ON for multiple files or
	// recursive, OFF for single-file/stdin — unless -H or -h is set.
	if !o.withFilenameSet {
		if len(files) > 1 || o.recursive {
			o.withFilename = true
		}
	}
	if o.noFilename {
		o.withFilename = false
	}

	anyMatch := false
	anyError := false
	if o.recursive {
		files, anyError = expand(c, &o, files)
	}
	type result struct {
		matched bool
		err     error
	}
	builtinutil.EachFile(ctx, c, files, func(c *command.Context, name string) result {
		matched, err := searchOne(c, &o, matcher, name)
		return result{matched, err}
	}, func(r result) bool {
		anyMatch = anyMatch || r.matched
		anyError = anyError || r.err != nil
		return o.quiet && anyMatch
	})
	if err := ctx.Err(); err != nil && !(o.quiet && anyMatch) {
		return builtinutil.Errorf(c.Stderr, "grep", 2, "%v", err)
	}

	// As in GNU grep a file that could not be read makes the status 2 even
	// when another file matched: the search was not complete.
	switch {
	case anyError && !(o.quiet && anyMatch):
		return command.Result{ExitCode: 2}
	case anyMatch:
		return command.Result{ExitCode: 0}
	default:
		return command.Result{ExitCode: 1}
	}
}

// matcher abstracts over RE2 and fixed-string match modes.
type matcher struct {
	regex      *regexp.Regexp
	may        func(line string) bool // false: regex cannot match the line
	mayFile    func(data []byte) bool // false: nothing in the file can match
	group      int                    // the submatch that is the match: 0, or what -w or \K keeps
	fixed      []string
	ignoreCase bool
	wordRegexp bool
	lineRegexp bool
	invert     bool
	fixedMode  bool
}

func buildMatcher(o opts) (*matcher, error) {
	m := &matcher{
		ignoreCase: o.ignoreCase,
		wordRegexp: o.wordRegexp,
		lineRegexp: o.lineRegexp,
		invert:     o.invert,
		fixedMode:  o.mode == ModeFixed,
	}
	if o.mode == ModeFixed {
		fixed := make([]string, 0, len(o.patterns))
		for _, p := range o.patterns {
			if o.ignoreCase {
				p = stdstrings.ToLower(p)
			}
			fixed = append(fixed, p)
		}
		m.fixed = fixed
		m.mayFile = builtinutil.AnyWord(fixed, o.ignoreCase)
		return m, nil
	}
	pats := make([]string, len(o.patterns))
	for i, p := range o.patterns {
		switch o.mode {
		case ModeBasic:
			pats[i] = basicPattern(p)
		case ModePerl:
			kept, err := keepOut(p)
			if err != nil {
				return nil, err
			}
			if kept != p && len(o.patterns) > 1 {
				return nil, fmt.Errorf(`\K is supported in a single pattern only`)
			}
			pats[i] = kept
		default:
			pats[i] = wordAnchors(p)
		}
	}
	// Combine all patterns with alternation.
	pat := stdstrings.Join(pats, "|")
	if o.wordRegexp {
		if stdstrings.Contains(pat, matchGroup) {
			return nil, fmt.Errorf(`-w cannot be combined with \K`)
		}
		pat = `(?:^|\W)` + matchGroup + pat + `)(?:$|\W)`
	}
	if o.lineRegexp {
		pat = `\A(?:` + pat + `)\z`
	}
	flags := ""
	if o.ignoreCase {
		flags = "(?i)"
	}
	re, err := regexp.Compile(flags + pat)
	if err != nil {
		for _, look := range []string{"(?=", "(?!", "(?<=", "(?<!"} {
			if stdstrings.Contains(pat, look) {
				return nil, fmt.Errorf(`lookaround %s is not supported; to leave text before the match out of the output use -P 'before\Kmatch'`, look+"...)")
			}
		}
		return nil, err
	}
	m.regex = re
	m.may, m.mayFile = builtinutil.Prefilter(re), builtinutil.PrefilterFile(re)
	m.group = max(re.SubexpIndex(matchGroupName), 0)
	return m, nil
}

// findMatch returns the match range or (-1,-1) if no match. For fixed
// mode the first matching pattern wins.
func (m *matcher) findMatch(line string) (start, end int, ok bool) {
	if m.fixedMode {
		hay := line
		if m.ignoreCase {
			hay = stdstrings.ToLower(line)
		}
		for _, p := range m.fixed {
			if m.lineRegexp {
				if hay == p {
					return 0, len(line), true
				}
				continue
			}
			if m.wordRegexp {
				idx := wordIndex(hay, p)
				if idx >= 0 {
					return idx, idx + len(p), true
				}
				continue
			}
			if idx := stdstrings.Index(hay, p); idx >= 0 {
				return idx, idx + len(p), true
			}
		}
		return -1, -1, false
	}
	if !m.may(line) {
		return -1, -1, false
	}
	loc := m.regex.FindStringSubmatchIndex(line)
	if loc == nil {
		return -1, -1, false
	}
	return loc[2*m.group], loc[2*m.group+1], true
}

// allMatches returns every non-overlapping match in line.
func (m *matcher) allMatches(line string) [][2]int {
	if m.fixedMode {
		var out [][2]int
		for _, p := range m.fixed {
			hay := line
			if m.ignoreCase {
				hay = stdstrings.ToLower(line)
			}
			start := 0
			for start < len(hay) {
				idx := stdstrings.Index(hay[start:], p)
				if idx < 0 {
					break
				}
				out = append(out, [2]int{start + idx, start + idx + len(p)})
				start += idx + len(p)
				if len(p) == 0 {
					break
				}
			}
		}
		// Sort by start; later we could merge overlaps.
		sort.Slice(out, func(i, j int) bool { return out[i][0] < out[j][0] })
		return out
	}
	if m.wordRegexp {
		// The character after a word may also be the one before the next, so
		// each search resumes at the end of the word itself.
		var out [][2]int
		for pos := 0; pos < len(line); {
			loc := m.regex.FindStringSubmatchIndex(line[pos:])
			if loc == nil {
				break
			}
			start, end := pos+loc[2*m.group], pos+loc[2*m.group+1]
			if end > start {
				out = append(out, [2]int{start, end})
			}
			pos = max(end, pos+1)
		}
		return out
	}
	locs := m.regex.FindAllStringSubmatchIndex(line, -1)
	out := make([][2]int, 0, len(locs))
	for _, l := range locs {
		// -o prints no empty matches.
		if start, end := l[2*m.group], l[2*m.group+1]; end > start {
			out = append(out, [2]int{start, end})
		}
	}
	return out
}

// matches reports whether the line matches honoring invert.
func (m *matcher) matches(line string) bool {
	_, _, ok := m.findMatch(line)
	if m.invert {
		return !ok
	}
	return ok
}

func wordIndex(hay, needle string) int {
	for start := 0; start <= len(hay)-len(needle); {
		idx := stdstrings.Index(hay[start:], needle)
		if idx < 0 {
			return -1
		}
		pos := start + idx
		left := pos == 0 || !isWord(rune(hay[pos-1]))
		right := pos+len(needle) == len(hay) || !isWord(rune(hay[pos+len(needle)]))
		if left && right {
			return pos
		}
		start = pos + 1
	}
	return -1
}

func isWord(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') ||
		(r >= '0' && r <= '9') || r == '_'
}

// expand puts the files of a folder in its place. It says true when a name
// could not be looked at.
func expand(c *command.Context, o *opts, names []string) (files []string, failed bool) {
	for _, name := range names {
		if name == "-" {
			files = append(files, name)
			continue
		}
		abs := builtinutil.ResolvePath(c.Cwd, name)
		fi, err := c.FS.Stat(abs)
		if err != nil {
			failed = true
			if !o.noMessages {
				_, _ = fmt.Fprintf(c.Stderr, "grep: %s: %v\n", name, err)
			}
			continue
		}
		if !fi.IsDir() {
			files = append(files, name)
			continue
		}
		var in []string
		collect(o, c, abs, name, &in)
		sort.Strings(in)
		files = append(files, in...)
	}
	return files, failed
}

func collect(o *opts, c *command.Context, abs, display string, out *[]string) {
	if o.ctx.Err() != nil {
		return
	}
	entries, err := c.FS.ReadDir(abs)
	if err != nil {
		return
	}
	for _, e := range entries {
		childAbs := path.Join(abs, e.Name())
		childDisp := path.Join(display, e.Name())
		if e.IsDir() {
			if matchGlob(nil, o.excludeDir, e.Name()) {
				collect(o, c, childAbs, childDisp, out)
			}
			continue
		}
		if matchGlob(o.includeGlob, o.excludeGlob, e.Name()) {
			*out = append(*out, childDisp)
		}
	}
}

func matchGlob(include, exclude []string, name string) bool {
	if len(include) > 0 {
		ok := false
		for _, g := range include {
			if matched, _ := path.Match(g, name); matched {
				ok = true
				break
			}
		}
		if !ok {
			return false
		}
	}
	for _, g := range exclude {
		if matched, _ := path.Match(g, name); matched {
			return false
		}
	}
	return true
}

func searchOne(c *command.Context, o *opts, m *matcher, name string) (bool, error) {
	r, closer, err := builtinutil.OpenInput(c, name)
	if err != nil {
		if !o.noMessages {
			_, _ = fmt.Fprintf(c.Stderr, "grep: %s: %v\n", name, err)
		}
		return false, err
	}
	if closer != nil {
		defer func() { _ = closer.Close() }()
	}
	data, err := builtinutil.ReadAll(r)
	if err != nil {
		if !o.noMessages {
			_, _ = fmt.Fprintf(c.Stderr, "grep: %s: %v\n", name, err)
		}
		return false, err
	}
	if o.skipBinary && bytes.IndexByte(data[:min(len(data), 32<<10)], 0) >= 0 {
		return false, nil
	}
	// Preserve trailing newline awareness. split on \n; last empty is dropped.
	var lines []string
	if m.invert || m.mayFile(data) {
		lines = splitLines(data)
	}

	displayName := name
	if name == "-" {
		displayName = "(standard input)"
	}

	count := 0
	var buf bytes.Buffer
	// For -A/-B context.
	type pending struct {
		num  int
		at   int
		text string
	}
	var trailing int // number of trailing context lines still to print
	var lastPrinted = -1
	// Sliding window for "before" context.
	var beforeBuf []pending

	emitLine := func(num, at int, text string, isMatch bool) {
		// Separator when there is a gap.
		if lastPrinted >= 0 && num > lastPrinted+1 && (o.after > 0 || o.before > 0) {
			buf.WriteString("--\n")
		}
		writeLine(&buf, o, m, displayName, num, at, text, isMatch)
		lastPrinted = num
	}

	at, next := 0, 0
	for idx, line := range lines {
		at, next = next, next+len(line)+1
		if idx%1024 == 0 && o.ctx.Err() != nil {
			return false, o.ctx.Err() // no count or lines of a part
		}
		if o.maxCountSet && count >= o.maxCount && trailing == 0 {
			break
		}
		num := idx + 1
		isMatch := (!o.maxCountSet || count < o.maxCount) && m.matches(line)
		if isMatch {
			count++
			// Flush before-context.
			for _, p := range beforeBuf {
				if p.num <= lastPrinted {
					continue
				}
				emitLine(p.num, p.at, p.text, false)
			}
			beforeBuf = nil
			emitLine(num, at, line, true)
			trailing = o.after
		} else if trailing > 0 {
			emitLine(num, at, line, false)
			trailing--
		} else if o.before > 0 {
			beforeBuf = append(beforeBuf, pending{num: num, at: at, text: line})
			if len(beforeBuf) > o.before {
				beforeBuf = beforeBuf[1:]
			}
		}
	}

	switch {
	case o.quiet:
		// no output
	case o.filesWithMatch:
		if count > 0 {
			_, _ = fmt.Fprintf(c.Stdout, "%s\n", displayName)
		}
	case o.filesWithoutMatch:
		if count == 0 {
			_, _ = fmt.Fprintf(c.Stdout, "%s\n", displayName)
		}
	case o.countOnly:
		if o.withFilename {
			_, _ = fmt.Fprintf(c.Stdout, "%s:%d\n", displayName, count)
		} else {
			_, _ = fmt.Fprintf(c.Stdout, "%d\n", count)
		}
	default:
		_, _ = c.Stdout.Write(buf.Bytes())
	}
	return count > 0, nil
}

func writeLine(buf *bytes.Buffer, o *opts, m *matcher, name string, num, at int, line string, isMatch bool) {
	if o.onlyMatching && isMatch {
		matches := m.allMatches(line)
		for _, mm := range matches {
			prefix := ""
			if o.withFilename {
				prefix += name + ":"
			}
			if o.lineNumber {
				prefix += fmt.Sprintf("%d:", num)
			}
			if o.byteOffset {
				prefix += fmt.Sprintf("%d:", at+mm[0])
			}
			buf.WriteString(prefix)
			buf.WriteString(line[mm[0]:mm[1]])
			buf.WriteByte('\n')
		}
		return
	}
	prefix := ""
	if o.withFilename {
		prefix += name
		if isMatch {
			prefix += ":"
		} else {
			prefix += "-"
		}
	}
	if o.lineNumber {
		if isMatch {
			prefix += fmt.Sprintf("%d:", num)
		} else {
			prefix += fmt.Sprintf("%d-", num)
		}
	}
	if o.byteOffset {
		if isMatch {
			prefix += fmt.Sprintf("%d:", at)
		} else {
			prefix += fmt.Sprintf("%d-", at)
		}
	}
	buf.WriteString(prefix)
	buf.WriteString(line)
	buf.WriteByte('\n')
}

func splitLines(data []byte) []string {
	if len(data) == 0 {
		return nil
	}
	s := stdstrings.TrimSuffix(string(data), "\n")
	if s == "" {
		return []string{""}
	}
	return stdstrings.Split(s, "\n")
}

func splitPatterns(s string) []string {
	if s == "" {
		return []string{""}
	}
	return stdstrings.Split(s, "\n")
}

func readPatternFile(c *command.Context, name string) ([]string, error) {
	r, closer, err := builtinutil.OpenInput(c, name)
	if err != nil {
		return nil, err
	}
	if closer != nil {
		defer func() { _ = closer.Close() }()
	}
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	// One pattern per line; trim trailing newline; keep blank lines
	// — they match every line per GNU grep.
	s := stdstrings.TrimSuffix(string(data), "\n")
	if s == "" {
		return nil, nil
	}
	return stdstrings.Split(s, "\n"), nil
}

func isDigits(s string) bool {
	_, err := parseInt(s)
	return err == nil
}

func parseInt(s string) (int, error) {
	n := 0
	if s == "" {
		return 0, fmt.Errorf("empty")
	}
	for _, ch := range s {
		if ch < '0' || ch > '9' {
			return 0, fmt.Errorf("not a number: %q", s)
		}
		n = n*10 + int(ch-'0')
	}
	return n, nil
}

func init() { command.RegisterBuiltin(New()) }
