// Package cancelfs is a file system for tests: it cancels a context in the
// middle of a command's work and counts what the command does afterwards.
package cancelfs

import (
	"context"
	"fmt"
	iofs "io/fs"
	"os"
	"strings"
	"sync"
	"testing"

	gbfs "github.com/FourCoreLabs/go-bash/fs"
	"github.com/FourCoreLabs/go-bash/fs/memfs"
)

// FS holds /tree with folders of one matching file each. Files are read several at a time.
type FS struct {
	gbfs.FileSystem
	Reads, Lists int // files read and folders listed
	mu           sync.Mutex
	at           string
	cancel       context.CancelFunc
}

// New makes a tree of n folders. The context is canceled by the first file
// that is read (at "read") or by the second folder that is listed ("list").
func New(t *testing.T, n int, at string, cancel context.CancelFunc) *FS {
	t.Helper()
	m := memfs.New()
	for i := range n {
		dir := fmt.Sprintf("/tree/d%03d", i)
		if err := m.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := m.WriteFile(dir+"/f.txt", []byte("x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return &FS{FileSystem: m, at: at, cancel: cancel}
}

func (f *FS) read(name string) {
	if !strings.HasSuffix(name, ".txt") {
		return // rg looks for ignore files
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Reads++
	if f.at == "read" {
		f.cancel()
	}
}

func (f *FS) OpenFile(name string, flag int, perm os.FileMode) (gbfs.File, error) {
	f.read(name)
	return f.FileSystem.OpenFile(name, flag, perm)
}

func (f *FS) ReadFile(name string) ([]byte, error) {
	f.read(name)
	return f.FileSystem.ReadFile(name)
}

func (f *FS) ReadDir(name string) ([]iofs.DirEntry, error) {
	f.Lists++
	if f.at == "list" && f.Lists == 2 {
		f.cancel()
	}
	return f.FileSystem.ReadDir(name)
}
