package builtinutil

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/FourCoreLabs/go-bash/command"
)

func TestEachFileKeepsTheOrder(t *testing.T) {
	var files []string
	want := ""
	for i := range 200 {
		files = append(files, fmt.Sprint(i))
		want += fmt.Sprintln(i)
	}
	var out, errs bytes.Buffer
	var now, most atomic.Int64
	EachFile(t.Context(), &command.Context{Stdout: &out, Stderr: &errs}, files, func(c *command.Context, name string) bool {
		if n := now.Add(1); n > most.Load() {
			most.Store(n)
		}
		defer now.Add(-1)
		time.Sleep(time.Duration(len(name)%2) * time.Millisecond)
		fmt.Fprintln(c.Stdout, name)
		return name == "150"
	}, func(done bool) bool { return done })
	if all := want[:strings.Index(want, "151\n")]; out.String() != all {
		t.Errorf("got %q", out.String())
	}
	if most.Load() < 2 || most.Load() > int64(AtOnce()) || now.Load() != 0 {
		t.Errorf("%d at once, %d left", most.Load(), now.Load())
	}
}

// Standard input can be read once, and a fault must reach the one who contains it.
func TestEachFileInOneStreamAndWithAFault(t *testing.T) {
	c := &command.Context{Stdout: &bytes.Buffer{}, Stderr: &bytes.Buffer{}}
	n := 0
	EachFile(context.Background(), c, []string{"a", "-", "b"}, func(*command.Context, string) bool { n++; return false }, func(b bool) bool { return b })
	if n != 3 {
		t.Error(n)
	}
	defer func() {
		if recover() != "bad" {
			t.Error("the fault is lost")
		}
	}()
	EachFile(context.Background(), c, []string{"a", "b"}, func(*command.Context, string) bool { panic("bad") }, func(b bool) bool { return b })
}
