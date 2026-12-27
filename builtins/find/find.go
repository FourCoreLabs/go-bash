// Package find implements the `find` built-in.
//
// Supports the GNU expression language: -name, -iname, -type, -size,
// -mtime, -mmin, -newer, -empty, -maxdepth, -mindepth, -prune, -print,
// -print0, -printf, -delete, -not, -and, -or, parens, -exec, -execdir. Numbers
// take + and - (more than, less than). Honors Context.Limits.MaxGlobOperations.
package find

import (
	"context"
	"fmt"
	"io"
	iofs "io/fs"
	"os"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/FourCoreLabs/go-bash/command"
	"github.com/FourCoreLabs/go-bash/internal/builtinutil"
)

const usage = "find [PATH...] [EXPRESSION]"
const helpText = `Usage: find [PATH...] [EXPRESSION]
Search for files in a directory hierarchy.

Operators:
  ( EXPR ) ! EXPR -not EXPR EXPR -a EXPR EXPR -o EXPR EXPR EXPR
Tests:
  -name PAT  -iname PAT  -path PAT  -ipath PAT  -type f|d|l[,...]
  -size [+-]N[c|k|M|G]  -mtime [+-]DAYS  -mmin [+-]MINUTES  -newer FILE
  -empty
Limits:
  -maxdepth N  -mindepth N
Actions:
  -print  -print0  -printf FORMAT  -prune  -delete  -exec CMD ;  -exec CMD {} +  -execdir CMD ;
  -printf takes %p %f %h %P %s %k %y %d %m %t %T@ %T+ %TY %Tm %Td %TH %TM %TS %% and \n \t \0`

// New returns the find command.
func New() command.Command { return command.Define("find", run) }

func run(ctx context.Context, args []string, c *command.Context) command.Result {
	var paths []string
	exprStart := len(args)
	for i := 1; i < len(args); i++ {
		a := args[i]
		if a == "--help" {
			builtinutil.PrintHelp(c.Stdout, helpText)
			return command.Result{ExitCode: 0}
		}
		if a == "(" || a == "!" || strings.HasPrefix(a, "-") && a != "-" {
			exprStart = i
			break
		}
		paths = append(paths, a)
	}
	if len(paths) == 0 {
		paths = []string{"."}
	}
	exprArgs := args[exprStart:]
	p := &parser{tokens: exprArgs, maxDepth: -1}
	expr, err := p.parseExpr()
	if err == nil && p.pos < len(p.tokens) {
		err = fmt.Errorf("unexpected %q", p.peek())
	}
	if err != nil {
		_ = builtinutil.Errorf(c.Stderr, "find", 2, "%v", err)
		return builtinutil.UsageError(c.Stderr, usage)
	}
	if expr == nil {
		expr = &node{kind: nPrint}
	} else if !containsAction(expr) {
		// implicit -print
		expr = &node{kind: nAnd, left: expr, right: &node{kind: nPrint}}
	}
	w := &walker{c: c, expr: expr, minDepth: p.minDepth, maxDepth: p.maxDepth, childrenFirst: p.deletes}
	for _, root := range paths {
		w.root = root
		if err := w.walk(ctx, builtinutil.ResolvePath(c.Cwd, root), root, 0); err != nil {
			w.fail(err)
			break
		}
	}
	for _, n := range w.batches {
		w.runBatch(ctx, n)
	}
	return command.Result{ExitCode: w.exit}
}

type walker struct {
	c                  *command.Context
	root               string // the starting point as written, for -printf %P
	expr               *node
	minDepth, maxDepth int  // maxDepth -1: no limit
	childrenFirst      bool // -delete empties a directory before removing it
	ops                int
	exit               int
	batches            []*node // "-exec ... +" actions with collected paths
}

func (w *walker) fail(err error) {
	_, _ = fmt.Fprintf(w.c.Stderr, "find: %v\n", err)
	w.exit = 1
}

// walk visits one path and what is below it. A path that can't be read is
// reported and skipped; the returned error stops the whole search.
func (w *walker) walk(ctx context.Context, abs, display string, depth int) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if limit := w.c.Limits.MaxGlobOperations; limit > 0 && w.ops >= limit {
		return fmt.Errorf("MaxGlobOperations exceeded")
	}
	w.ops++
	fi, err := w.c.FS.Lstat(abs)
	if err != nil {
		w.fail(err)
		return nil
	}
	pruned := false
	visit := func() {
		if depth >= w.minDepth {
			w.eval(ctx, w.expr, abs, display, depth, fi, &pruned)
		}
	}
	if !w.childrenFirst {
		visit()
	}
	if fi.IsDir() && !pruned && (w.maxDepth < 0 || depth < w.maxDepth) {
		entries, err := w.c.FS.ReadDir(abs)
		if err != nil {
			w.fail(err)
		}
		for _, e := range entries {
			if err := w.walk(ctx, path.Join(abs, e.Name()), joinDisplay(display, e.Name()), depth+1); err != nil {
				return err
			}
		}
	}
	if w.childrenFirst {
		visit()
	}
	return nil
}

// joinDisplay keeps the starting point as it was written: "find ." prints
// "./a", which -path './x/*' patterns rely on.
func joinDisplay(dir, name string) string {
	return strings.TrimSuffix(dir, "/") + "/" + name
}

// ---- Expression AST ----

type nodeKind int

const (
	nName nodeKind = iota
	nIName
	nType
	nSize
	nMtime
	nNewer
	nPath
	nIPath
	nPrint
	nPrint0
	nPrintf
	nEmpty
	nMmin
	nTrue // -maxdepth and -mindepth, which act on the whole walk
	nDelete
	nPrune
	nExec
	nExecdir
	nNot
	nAnd
	nOr
)

type node struct {
	kind     nodeKind
	str      string
	num      int64
	sign     byte // '+' more than num, '-' less than, 0 exactly
	suffix   byte // for -size
	execArgs []string
	batch    bool     // -exec ... +
	found    []string // paths collected for the batch
	left     *node
	right    *node
}

type parser struct {
	tokens             []string
	pos                int
	minDepth, maxDepth int
	deletes            bool
}

func (p *parser) peek() string {
	if p.pos >= len(p.tokens) {
		return ""
	}
	return p.tokens[p.pos]
}

func (p *parser) next() string {
	if p.pos >= len(p.tokens) {
		return ""
	}
	t := p.tokens[p.pos]
	p.pos++
	return t
}

func (p *parser) parseExpr() (*node, error) {
	return p.parseOr()
}

func (p *parser) parseOr() (*node, error) {
	l, err := p.parseAnd()
	if err != nil {
		return nil, err
	}
	for p.peek() == "-or" || p.peek() == "-o" {
		p.next()
		r, err := p.parseAnd()
		if err != nil {
			return nil, err
		}
		l = &node{kind: nOr, left: l, right: r}
	}
	return l, nil
}

func (p *parser) parseAnd() (*node, error) {
	l, err := p.parseNot()
	if err != nil {
		return nil, err
	}
	for {
		t := p.peek()
		if t == "" || t == ")" || t == "-or" || t == "-o" {
			break
		}
		if t == "-and" || t == "-a" {
			p.next()
		}
		r, err := p.parseNot()
		if err != nil {
			return nil, err
		}
		l = &node{kind: nAnd, left: l, right: r}
	}
	return l, nil
}

func (p *parser) parseNot() (*node, error) {
	if p.peek() == "!" || p.peek() == "-not" {
		p.next()
		x, err := p.parseNot()
		if err != nil {
			return nil, err
		}
		return &node{kind: nNot, left: x}, nil
	}
	return p.parsePrimary()
}

func (p *parser) parsePrimary() (*node, error) {
	t := p.next()
	if t == "" {
		return nil, nil
	}
	if t == "(" {
		x, err := p.parseExpr()
		if err != nil {
			return nil, err
		}
		if p.next() != ")" {
			return nil, fmt.Errorf("missing )")
		}
		return x, nil
	}
	switch t {
	case "-name":
		return &node{kind: nName, str: p.next()}, nil
	case "-iname":
		return &node{kind: nIName, str: p.next()}, nil
	case "-path":
		return &node{kind: nPath, str: p.next()}, nil
	case "-ipath":
		return &node{kind: nIPath, str: p.next()}, nil
	case "-type":
		kinds := p.next()
		for _, k := range strings.Split(kinds, ",") {
			if k != "f" && k != "d" && k != "l" {
				return nil, fmt.Errorf("-type %q: use f, d or l", kinds)
			}
		}
		return &node{kind: nType, str: kinds}, nil
	case "-size":
		s := p.next()
		suffix := byte(0)
		if s != "" && (s[len(s)-1] < '0' || s[len(s)-1] > '9') {
			suffix = s[len(s)-1]
			s = s[:len(s)-1]
			if strings.IndexByte("bckMG", suffix) < 0 {
				return nil, fmt.Errorf("-size unit %q: use c, k, M or G", suffix)
			}
		}
		n, err := numberNode(nSize, t, s)
		if err != nil {
			return nil, err
		}
		n.suffix = suffix
		return n, nil
	case "-mtime":
		return numberNode(nMtime, t, p.next())
	case "-mmin":
		return numberNode(nMmin, t, p.next())
	case "-maxdepth", "-mindepth":
		n, err := strconv.Atoi(p.next())
		if err != nil || n < 0 {
			return nil, fmt.Errorf("%s takes a number", t)
		}
		if t == "-maxdepth" {
			p.maxDepth = n
		} else {
			p.minDepth = n
		}
		return &node{kind: nTrue}, nil
	case "-empty":
		return &node{kind: nEmpty}, nil
	case "-delete":
		p.deletes = true
		return &node{kind: nDelete}, nil
	case "-newer":
		return &node{kind: nNewer, str: p.next()}, nil
	case "-print":
		return &node{kind: nPrint}, nil
	case "-print0":
		return &node{kind: nPrint0}, nil
	case "-printf":
		n := &node{kind: nPrintf, str: p.next()}
		if _, err := formatEntry(n.str, "", "", 0, nil); err != nil {
			return nil, err
		}
		return n, nil
	case "-prune":
		return &node{kind: nPrune}, nil
	case "-exec":
		return p.parseExec(nExec)
	case "-execdir":
		return p.parseExec(nExecdir)
	}
	return nil, fmt.Errorf("unknown predicate %q", t)
}

func (p *parser) parseExec(k nodeKind) (*node, error) {
	var as []string
	for {
		t := p.next()
		if t == "" {
			return nil, fmt.Errorf(`-exec needs a terminating \\; or +`)
		}
		if t == ";" {
			break
		}
		if t == "+" && k == nExec && len(as) > 0 && as[len(as)-1] == "{}" {
			return &node{kind: k, execArgs: as[:len(as)-1], batch: true}, nil
		}
		as = append(as, t)
	}
	return &node{kind: k, execArgs: as}, nil
}

func numberNode(k nodeKind, test, s string) (*node, error) {
	n := &node{kind: k}
	if s != "" && (s[0] == '+' || s[0] == '-') {
		n.sign = s[0]
		s = s[1:]
	}
	num, err := strconv.ParseUint(s, 10, 63)
	if err != nil {
		return nil, fmt.Errorf("%s takes a number, or +N or -N", test)
	}
	n.num = int64(num)
	return n, nil
}

func containsAction(n *node) bool {
	if n == nil {
		return false
	}
	switch n.kind {
	case nPrint, nPrint0, nPrintf, nExec, nExecdir, nDelete:
		return true
	}
	return containsAction(n.left) || containsAction(n.right)
}

func (w *walker) eval(ctx context.Context, n *node, abs, display string, depth int, fi os.FileInfo, pruned *bool) bool {
	c := w.c
	if n == nil {
		return true
	}
	switch n.kind {
	case nName:
		ok, _ := path.Match(n.str, path.Base(display))
		return ok
	case nIName:
		ok, _ := path.Match(strings.ToLower(n.str), strings.ToLower(path.Base(display)))
		return ok
	case nPath:
		return matchPath(n.str, display)
	case nIPath:
		return matchPath(strings.ToLower(n.str), strings.ToLower(display))
	case nType:
		return matchType(n.str, fi)
	case nSize:
		return matchSize(n, fi)
	case nMtime:
		return n.matchN(int64(time.Since(fi.ModTime()).Hours() / 24))
	case nMmin:
		// Minutes round up, as in GNU: -mmin -5 is the last five minutes.
		return n.matchN(int64((time.Since(fi.ModTime()) + time.Minute - 1) / time.Minute))
	case nEmpty:
		if fi.IsDir() {
			entries, err := c.FS.ReadDir(abs)
			return err == nil && len(entries) == 0
		}
		return fi.Mode().IsRegular() && fi.Size() == 0
	case nTrue:
		return true
	case nDelete:
		if err := c.FS.Remove(abs); err != nil {
			w.fail(err)
			return false
		}
		return true
	case nNewer:
		ref, err := c.FS.Stat(builtinutil.ResolvePath(c.Cwd, n.str))
		if err != nil {
			return false
		}
		return fi.ModTime().After(ref.ModTime())
	case nPrint:
		_, _ = fmt.Fprintln(c.Stdout, display)
		return true
	case nPrint0:
		_, _ = io.WriteString(c.Stdout, display)
		_, _ = c.Stdout.Write([]byte{0})
		return true
	case nPrintf:
		s, _ := formatEntry(n.str, w.root, display, depth, fi)
		_, _ = io.WriteString(c.Stdout, s)
		return true
	case nPrune:
		*pruned = true
		return true
	case nExec, nExecdir:
		if n.batch {
			if n.found == nil {
				w.batches = append(w.batches, n)
			}
			n.found = append(n.found, display)
			return true
		}
		return runExec(ctx, c, n, abs, display)
	case nNot:
		return !w.eval(ctx, n.left, abs, display, depth, fi, pruned)
	case nAnd:
		if !w.eval(ctx, n.left, abs, display, depth, fi, pruned) {
			return false
		}
		return w.eval(ctx, n.right, abs, display, depth, fi, pruned)
	case nOr:
		if w.eval(ctx, n.left, abs, display, depth, fi, pruned) {
			return true
		}
		return w.eval(ctx, n.right, abs, display, depth, fi, pruned)
	}
	return false
}

// formatEntry writes one -printf FORMAT. With no file (fi nil) it only checks
// that every directive is one we know, so a typo fails before the search.
func formatEntry(format, root, display string, depth int, fi os.FileInfo) (string, error) {
	var b strings.Builder
	put := func(value func() string) {
		if fi != nil {
			b.WriteString(value())
		}
	}
	for i := 0; i < len(format); i++ {
		ch := format[i]
		if ch != '%' && ch != '\\' || i+1 == len(format) {
			b.WriteByte(ch)
			continue
		}
		i++
		if ch == '\\' {
			switch format[i] {
			case 'n':
				b.WriteByte('\n')
			case 't':
				b.WriteByte('\t')
			case '0':
				b.WriteByte(0)
			case '\\':
				b.WriteByte('\\')
			default:
				return "", fmt.Errorf("-printf: unknown escape \\%c", format[i])
			}
			continue
		}
		switch format[i] {
		case '%':
			b.WriteByte('%')
		case 'p':
			put(func() string { return display })
		case 'f':
			put(func() string { return path.Base(display) })
		case 'h':
			put(func() string { return path.Dir(display) })
		case 'P':
			put(func() string { return strings.TrimPrefix(strings.TrimPrefix(display, root), "/") })
		case 's':
			put(func() string { return strconv.FormatInt(fi.Size(), 10) })
		case 'k':
			put(func() string { return strconv.FormatInt((fi.Size()+1023)/1024, 10) })
		case 'd':
			put(func() string { return strconv.Itoa(depth) })
		case 'm':
			put(func() string { return strconv.FormatInt(int64(fi.Mode().Perm()), 8) })
		case 'y':
			put(func() string {
				switch {
				case fi.IsDir():
					return "d"
				case fi.Mode()&iofs.ModeSymlink != 0:
					return "l"
				}
				return "f"
			})
		case 't':
			put(func() string { return fi.ModTime().Format("Mon Jan _2 15:04:05.0000000000 2006") })
		case 'T':
			i++
			if i == len(format) {
				return "", fmt.Errorf("-printf: %%T needs a letter, such as %%T+ or %%TY")
			}
			if format[i] == '@' {
				put(func() string {
					return fmt.Sprintf("%d.%010d", fi.ModTime().Unix(), fi.ModTime().Nanosecond()*10)
				})
				continue
			}
			layout, ok := map[byte]string{
				'+': "2006-01-02+15:04:05.0000000000", 'F': "2006-01-02", 'T': "15:04:05.0000000000",
				'Y': "2006", 'm': "01", 'b': "Jan", 'd': "02", 'H': "15", 'M': "04", 'S': "05.0000000000",
			}[format[i]]
			if !ok {
				return "", fmt.Errorf("-printf: unknown directive %%T%c", format[i])
			}
			put(func() string { return fi.ModTime().Format(layout) })
		default:
			return "", fmt.Errorf("-printf: unknown directive %%%c", format[i])
		}
	}
	return b.String(), nil
}

func matchType(kinds string, fi os.FileInfo) bool {
	for _, k := range strings.Split(kinds, ",") {
		if k == "f" && fi.Mode().IsRegular() || k == "d" && fi.IsDir() || k == "l" && fi.Mode()&iofs.ModeSymlink != 0 {
			return true
		}
	}
	return false
}

// matchPath matches a whole path; unlike in a shell glob, * and ? also match
// a slash.
func matchPath(pattern, name string) bool {
	hide := strings.NewReplacer("/", "\x00")
	ok, _ := path.Match(hide.Replace(pattern), hide.Replace(name))
	return ok
}

func matchSize(n *node, fi os.FileInfo) bool {
	size := fi.Size()
	div := int64(512) // default: 512-byte blocks
	switch n.suffix {
	case 'c':
		div = 1
	case 'k':
		div = 1024
	case 'M':
		div = 1024 * 1024
	case 'G':
		div = 1024 * 1024 * 1024
	case 'b', 0:
		div = 512
	}
	blocks := (size + div - 1) / div
	return n.matchN(blocks)
}

func (n *node) matchN(value int64) bool {
	switch n.sign {
	case '+':
		return value > n.num
	case '-':
		return value < n.num
	}
	return value == n.num
}

// runBatch runs "-exec CMD {} +" once over every path it collected.
func (w *walker) runBatch(ctx context.Context, n *node) {
	args := append(append([]string{}, n.execArgs...), n.found...)
	if !runExec(ctx, w.c, &node{kind: nExec, execArgs: args}, "", "{}") {
		w.exit = 1
	}
}

func runExec(ctx context.Context, c *command.Context, n *node, abs, display string) bool {
	if c.Registry == nil {
		return false
	}
	args := make([]string, 0, len(n.execArgs))
	for _, a := range n.execArgs {
		args = append(args, strings.ReplaceAll(a, "{}", display))
	}
	if len(args) == 0 {
		return false
	}
	cmd, ok := c.Registry.Lookup(args[0])
	if !ok {
		_, _ = fmt.Fprintf(c.Stderr, "find: -exec: %s: not found\n", args[0])
		return false
	}
	subCwd := c.Cwd
	if n.kind == nExecdir {
		subCwd = path.Dir(abs)
	}
	sub := *c
	sub.Cwd = subCwd
	res := cmd.Execute(ctx, args, &sub)
	return res.ExitCode == 0
}

func init() { command.RegisterBuiltin(New()) }
