//go:build unix

package atomicfile

import (
	"os"
	"path/filepath"
	"testing"
)

// A configuration kept elsewhere and linked into place (a dotfiles repository) stays linked: the write replaces
// the file the link points to, not the link.
func TestWritingThroughASymlinkKeepsTheLink(t *testing.T) {
	d := t.TempDir()
	target := filepath.Join(d, "real.json")
	if err := os.WriteFile(target, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(d, "config.json")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if err := Write(link, []byte("new"), 0o600); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Lstat(link); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("the link was replaced by a file: %v %v", fi, err)
	}
	if b, _ := os.ReadFile(target); string(b) != "new" {
		t.Fatalf("the linked file holds %q", b)
	}
}
