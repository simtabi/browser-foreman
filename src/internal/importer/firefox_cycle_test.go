package importer

import (
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/simtabi/browser-foreman/src/internal/store"
)

// A damaged places.sqlite can make a folder its own parent, or repeat an id. Each folder must be read once, so such
// a file reads in a moment rather than expanding into every path of a cycle (2^60 folders here before the fix).
func TestAFirefoxFolderThatIsItsOwnParentIsReadOnce(t *testing.T) {
	p := filepath.Join(t.TempDir(), "places.sqlite")
	db, err := sql.Open("sqlite", "file:"+p)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		"CREATE TABLE moz_places (id INTEGER, url TEXT)",
		"CREATE TABLE moz_bookmarks (id INTEGER, parent INTEGER, type INTEGER, title TEXT, dateAdded INTEGER, guid TEXT, fk INTEGER, position INTEGER)",
		"INSERT INTO moz_places VALUES (9, 'https://example.org/')",
		"INSERT INTO moz_bookmarks VALUES (1, 0, 2, 'root', 0, 'toolbar_____', NULL, 0)",
		"INSERT INTO moz_bookmarks VALUES (5, 1, 2, 'a', 0, 'g1', NULL, 0)",
		"INSERT INTO moz_bookmarks VALUES (5, 5, 2, 'b', 0, 'g2', NULL, 1)",
		"INSERT INTO moz_bookmarks VALUES (5, 5, 2, 'c', 0, 'g3', NULL, 2)",
		"INSERT INTO moz_bookmarks VALUES (7, 5, 1, 'kept', 0, 'g4', 9, 3)",
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()
	type result struct {
		folders, bookmarks int
		err                error
	}
	done := make(chan result, 1)
	go func() {
		tree, err := ReadFirefoxFile(p)
		var r result
		r.err = err
		if err == nil {
			var count func(n *store.Node)
			count = func(n *store.Node) {
				if n.Kind == store.KindFolder {
					r.folders++
				} else {
					r.bookmarks++
				}
				for _, c := range n.Children {
					count(c)
				}
			}
			count(tree.Root)
		}
		done <- r
	}()
	select {
	case r := <-done:
		if r.err != nil {
			t.Fatal(r.err)
		}
		if r.bookmarks != 1 || r.folders > 6 {
			t.Fatalf("read %d folders and %d bookmarks; want the folder read once and its one bookmark", r.folders, r.bookmarks)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("still reading after 10 s: the folder is being expanded through its own cycle")
	}
}
