package rwfs_test

import (
	"errors"
	"os"
	"testing"

	gobashfs "github.com/FourCoreLabs/go-bash/fs"
	"github.com/FourCoreLabs/go-bash/fs/fstest"
	"github.com/FourCoreLabs/go-bash/fs/rwfs"
)

func TestContract(t *testing.T) {
	fstest.Run(t, fstest.Suite{
		Name: "rwfs",
		New: func(t *testing.T) (gobashfs.FileSystem, func()) {
			root := t.TempDir()
			fs, err := rwfs.New(rwfs.Options{Root: root, AllowSymlinks: true})
			if err != nil {
				t.Fatalf("rwfs.New: %v", err)
			}
			return fs, func() {}
		},
		SupportsSymlnk: true,
		SupportsHardLn: true,
		SupportsChmod:  true,
		SupportsChtime: true,
	})
}

// TestPathTraversalRejected confirms that "/../../../etc/passwd"
// resolves to a path inside the sandbox root (which won't exist there),
// not to the host /etc/passwd.
func TestPathTraversalRejected(t *testing.T) {
	root := t.TempDir()
	fs, err := rwfs.New(rwfs.Options{Root: root, AllowSymlinks: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fs.ReadFile("/../../etc/passwd"); err == nil {
		t.Errorf("traversal succeeded; expected error")
	}
}

func TestImpossibleNameDoesNotExist(t *testing.T) {
	f, err := rwfs.New(rwfs.Options{Root: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"/*", "/a?b"} {
		_, stat := f.Stat(name)
		_, lstat := f.Lstat(name)
		_, read := f.OpenFile(name, os.O_RDONLY, 0)
		for _, err := range []error{stat, lstat, read, f.Remove(name)} {
			if !errors.Is(err, os.ErrNotExist) {
				t.Errorf("%s: %v", name, err)
			}
		}
	}
}
