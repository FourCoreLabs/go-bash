package builtinutil

import (
	"bytes"
	"context"
	"runtime"
	"sync"

	"github.com/FourCoreLabs/go-bash/command"
)

// AtOnce is how many files EachFile looks at together.
func AtOnce() int { return max(2, runtime.NumCPU()) }

// EachFile calls do for every file, several at a time, and writes what each
// printed in the order of the files. It ends early when stop says so of a
// result, or when ctx ends; do is not called for files after that, except for
// those already begun. Standard input is one stream, so a list that names it
// ("-") is done one after the other.
func EachFile[T any](ctx context.Context, c *command.Context, files []string, do func(c *command.Context, name string) T, stop func(T) bool) {
	type answer struct {
		out, err bytes.Buffer
		val      T
		ran      bool
		panic    any
	}
	jobs := AtOnce()
	for _, f := range files {
		if f == "-" {
			jobs = 1
		}
	}
	if jobs == 1 || len(files) < 2 {
		for _, f := range files {
			if ctx.Err() != nil || stop(do(c, f)) {
				return
			}
		}
		return
	}
	ctx, cancel := context.WithCancel(ctx)
	// The queue holds the files in work or waiting to be printed, so what one
	// slow file holds up stays small.
	queue := make(chan chan *answer, 2*jobs)
	slots := make(chan bool, jobs)
	var wg sync.WaitGroup
	defer func() { // nothing goes on reading after the command has ended
		cancel()
		for range queue {
		}
		wg.Wait()
	}()
	go func() {
		defer close(queue)
		for _, f := range files {
			done := make(chan *answer, 1)
			select {
			case queue <- done:
			case <-ctx.Done():
				return
			}
			slots <- true
			wg.Go(func() {
				a := &answer{}
				defer func() {
					a.panic = recover()
					<-slots
					done <- a
				}()
				if ctx.Err() == nil {
					own := *c
					own.Stdout, own.Stderr = &a.out, &a.err
					a.ran = true
					a.val = do(&own, f)
				}
			})
		}
	}()
	for done := range queue {
		a := <-done
		if a.panic != nil {
			panic(a.panic) // where the caller contains it
		}
		if !a.ran {
			return
		}
		_, _ = a.err.WriteTo(c.Stderr)
		_, _ = a.out.WriteTo(c.Stdout)
		if stop(a.val) {
			return
		}
	}
}
