# FourCoreLabs/go-bash

A fork of [mark3labs/go-bash](https://github.com/mark3labs/go-bash) (MIT, see
`LICENSE`) for sandboxed agent shells.

```
go get github.com/FourCoreLabs/go-bash@latest
```

The module path is `github.com/FourCoreLabs/go-bash`, and it builds on
[`github.com/FourCoreLabs/sh`](https://github.com/FourCoreLabs/sh), our fork of
mvdan/sh. Both are required by their own paths, so no consumer needs a `replace`
directive or a vendored copy of mvdan/sh. Versions start at v1.0.0.

## Base

Upstream mark3labs/go-bash **`a055aa7`** (v0.1.0), imported without history.
`git diff <import commit> HEAD` shows everything this fork changes.

| Commit | Change |
|---|---|
| Import mark3labs/go-bash a055aa7 | Upstream tree, verbatim |
| FourCore fixes for embedding go-bash in agent sandboxes | The fixes listed below |
| Declare module github.com/FourCoreLabs/go-bash | Module path and import rewrite |
| Build on github.com/FourCoreLabs/sh | `mvdan.cc/sh/v3` replaced by `github.com/FourCoreLabs/sh` |

## Releases

| Version | sh | Contents |
|---|---|---|
| v1.1.0 | v1.1.0 | Globbing works over the virtual filesystem on Windows. Includes go.sum for sh. |
| v1.0.0 | v1.0.0 | First release on FourCoreLabs/sh. Its go.sum lacks sh's entries, so building go-bash on its own at v1.0.0 needs `go mod tidy`; importers are unaffected. Use v1.1.0. |

## The fixes

* `builtins/cd`, `ls`, `rg`: resolve virtual paths, and the active runner is
  reachable so `cd` can move it.
* `caps.go`: expansion caps treat a here-document body as data. Braces in it
  never count, and a quoted body isn't searched for substitutions.
* `options.go`, `bash.go`, `interp/runner.go`: `BashOptions.ShellOptions`
  applies interpreter options at construction (`{"-o", "pipefail"}`).
* `builtins/rg`: output matches real ripgrep when piped, which is the only
  mode a virtual shell has:
  * no line numbers unless `-n`
  * `file:text` lines when a directory or several paths are searched
  * `-H`/`-I`/`--heading`/`--no-heading` are supported
  * stdin is searched when piped and no path is given

  This differs from upstream, which always prints line numbers with a path
  prefix, so the rg test and `fixtures/rg/basic.json` keep the fork's
  expectations.
* `builtins/grep`, `egrep`, `fgrep`, `rg`: a search ends when the caller's
  context does. It prints the matches of the files it finished and has status 2.
  `grep.RunContext` takes the context; `grep.Run` is kept for callers that have
  none.
* `builtins/grep`, `rg`: lines that lack every word a match must contain are
  skipped before Go's regexp sees them (`internal/builtinutil/prefilter.go`),
  and files that lack them all before they are taken apart into lines. Files
  are read several at a time and printed in their order (`each.go`). Windows
  checks a file when it is opened for the first time, so the first search of a
  new tree of 6,700 files took 70 seconds and now takes 7; later ones took 1.7
  and take 0.5.
* `builtins/grep`: `-b`, `-I` and `--exclude-dir`. `builtins/nl`: `-v`.
* `builtins/bash`: `bash s.sh a b` and `bash -c '...' name a` give the script
  its arguments. They were dropped without a word.
* `fs/rwfs`: on Windows a name that no file can have is a file that does not
  exist, so `rm -f *` in an empty folder is no error.
* `builtins/head` keeps only what it prints and stops reading a file there; a pipe
  is read to its end and thrown away. `builtins/yes` writes blocks of 64 KB.
* `fs/mountfs`: `Options.Rename` maps a requested path before its mount is looked
  up, so a host can accept `D:/x` for its mount `/d`.
* `result.go`, `bash.go`: `BashExecResult.Cwd` reports the directory the script
  finished in, so a host can carry `cd` across executions.
* `interp/runner.go`: every runner uses the sh fork's `VFSPaths()`, because
  gobash always runs over a virtual filesystem.
* `command/define.go`, `builtins/sort`: builtin panics are contained by a
  recover in `Define`, plus a sort key-range guard. Panics in shell goroutines
  (pipeline stages, background jobs) are contained by the sh fork's
  `recoverStage`.
* `builtins/awk`: `ENVIRON` holds the script's environment. Upstream gave it
  the host process's, because goawk falls back to `os.Environ()`. `$HOME` had
  the same fallback in the sh fork, so `bash.go` always sets it.
* `sort`, `jq`, `grep`, `sed`, `find`, `join`, `printf`, `awk`, `wc` and smaller
  commands: results match GNU, and an option that is not supported is named
  in the error. `gnu_idioms_test.go` holds the recorded GNU output.

## Known limitations on Windows

These failures exist upstream too:

* **Process substitution** (`<(...)`) is unsupported on Windows upstream.
* Some `awk`, `rwfs` and `sandbox` tests assume POSIX line endings, symlink
  privileges or permissions.

## Updating from upstream

There is no shared history, so updates are applied as diffs:

1. In an upstream clone: `git diff a055aa7 <new commit> > up.patch`
2. Rewrite paths: `sed -i 's#github.com/mark3labs/go-bash#github.com/FourCoreLabs/go-bash#g; s#mvdan.cc/sh/v3#github.com/FourCoreLabs/sh#g' up.patch`
3. Here: `git apply -3 up.patch`, resolve, run `go test ./...`, and commit as
   "Update to mark3labs/go-bash <commit>". Update the Base section above.
