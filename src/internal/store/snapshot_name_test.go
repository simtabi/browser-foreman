package store

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A history entry names its tree by the tree's SHA-256. One naming anything else, as an edited history.jsonl could,
// is refused rather than read as a path: "../../x" would otherwise read a file outside the store.
func TestAHistoryEntryNamingNoHashIsNotReadAsAPath(t *testing.T) {
	dir := t.TempDir()
	s, err := OpenJSON(dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := s.CreateWorkspace(ctx, "w", "W", time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Commit(ctx, "w", 0, Change{Op: "import", Summary: "x", Tree: Tree{Root: &Node{ID: "root", Kind: KindFolder}}}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.State(ctx, "w", 0); err != nil {
		t.Fatalf("a good entry: %v", err)
	}
	outside := filepath.Join(dir, "outside.json")
	if err := os.WriteFile(outside, []byte(`{"root":{"id":"root","kind":"folder","title":"read from outside"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	hist := filepath.Join(dir, "json", "workspaces", "w", "history.jsonl")
	b, err := os.ReadFile(hist)
	if err != nil {
		t.Fatal(err)
	}
	line := string(b)
	i := strings.Index(line, `"snap":"`)
	if i < 0 {
		t.Fatalf("no snap field in %s", line)
	}
	j := strings.Index(line[i+8:], `"`)
	edited := line[:i+8] + "../../outside" + line[i+8+j:]
	if err := os.WriteFile(hist, []byte(edited), 0o600); err != nil {
		t.Fatal(err)
	}
	tree, _, err := s.State(ctx, "w", 0)
	if err == nil {
		t.Fatalf("read %q through an edited history entry", tree.Root.Title)
	}
}
