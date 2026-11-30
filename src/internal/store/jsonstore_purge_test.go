package store

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Finder writes .DS_Store into any folder it shows. Purging a workspace must not fail on such a file after the
// workspace is already gone, which left its unused snapshots behind and reported an error for a purge that happened.
func TestPurgeIgnoresAStrayFileAmongTheWorkspaces(t *testing.T) {
	d := t.TempDir()
	s, err := OpenJSON(d)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := s.CreateWorkspace(ctx, "a", "A", time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(d, "json", "workspaces", ".DS_Store"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.PurgeWorkspace(ctx, "a"); err != nil {
		t.Fatalf("purge: %v", err)
	}
	if _, err := os.Stat(filepath.Join(d, "json", "workspaces", "a")); !os.IsNotExist(err) {
		t.Fatalf("the workspace folder is still there: %v", err)
	}
}
