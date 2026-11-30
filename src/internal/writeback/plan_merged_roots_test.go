package writeback

import (
	"testing"

	"github.com/simtabi/browser-foreman/src/internal/store"
)

// Two top folders that both stand for the bar each hold a "Work" folder. The bar they make holds one Work, with what
// both held, and the profile's own Work keeps its id.
func TestSameNamedFoldersOfMergedRootsAreOneFolder(t *testing.T) {
	base := tree(
		f("n1", "Bookmarks bar", f("n2", "Work", b("n3", "X", "https://x.example/"))),
		f("n4", "Other bookmarks"),
		f("n5", "Bookmarks Toolbar", f("n6", "Work", b("n7", "Y", "https://y.example/"))),
	)
	theirs := chromeTree([]*store.Node{f("10", "Work", b("11", "X", "https://x.example/"), b("12", "Y", "https://y.example/"))}, nil, nil)
	for _, mode := range []Mode{Merge, Replace} {
		target, rep, err := Plan(base, base, theirs, mode)
		if err != nil {
			t.Fatal(err)
		}
		bar := target.Root.Children[0]
		if len(bar.Children) != 1 || bar.Children[0].ID != "10" || len(bar.Children[0].Children) != 2 {
			t.Fatalf("%s: the bar holds %v; want one Work (id 10) with both bookmarks", mode, folderTitles(bar))
		}
		if len(rep.Removed)+len(rep.Added)+len(rep.Moved) != 0 {
			t.Fatalf("%s: removed %v, added %v, moved %v; want nothing", mode, titles(rep.Removed), titles(rep.Added), titles(rep.Moved))
		}
	}
}

// Two folders of one name side by side in the same folder are the user's own, and stay two.
func TestSameNamedSiblingFoldersStayTwo(t *testing.T) {
	base := tree(f("n1", "Bookmarks bar", f("n2", "Work", b("n3", "X", "https://x.example/")), f("n4", "Work", b("n5", "Y", "https://y.example/"))), f("n6", "Other bookmarks"))
	theirs := chromeTree([]*store.Node{f("10", "Work", b("11", "X", "https://x.example/")), f("13", "Work", b("12", "Y", "https://y.example/"))}, nil, nil)
	target, rep, err := Plan(base, base, theirs, Merge)
	if err != nil {
		t.Fatal(err)
	}
	if bar := target.Root.Children[0]; len(bar.Children) != 2 || !rep.Empty() {
		t.Fatalf("the bar holds %v, report %+v; want both Work folders and no change", folderTitles(bar), rep)
	}
}
