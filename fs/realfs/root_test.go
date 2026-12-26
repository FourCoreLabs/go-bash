package realfs

import (
	"path/filepath"
	"testing"
)

// The root of a drive, and "/" on Unix, already end in a separator.
func TestResolveUnderAFilesystemRoot(t *testing.T) {
	wd, err := filepath.Abs(".")
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.VolumeName(wd) + string(filepath.Separator)
	got, _, err := ResolveAndValidate(root, "/a/b.txt", true)
	if want := filepath.Join(root, "a", "b.txt"); err != nil || got != want {
		t.Fatalf("got %q, %v; want %q", got, err, want)
	}
	if pathWithin(filepath.Join(root, "a"), filepath.Join(root, "ab")) {
		t.Fatal("a sibling with the same prefix is not inside the root")
	}
}
