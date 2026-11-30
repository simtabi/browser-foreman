package writeback

import (
	"testing"

	"github.com/simtabi/browser-foreman/src/internal/store"
)

func chromeTree(bar, other, mobile []*store.Node) store.Tree {
	return tree(f("1", "Bookmarks bar", bar...), f("2", "Other bookmarks", other...), f("3", "Mobile bookmarks", mobile...))
}

// A top folder of the workspace that is no root ("Imported") goes in Other bookmarks, with what it holds; the write
// used to leave it out, removing its bookmarks from the browser.
func TestATopFolderThatIsNoRootGoesInOther(t *testing.T) {
	base := tree(f("n1", "Bookmarks bar"), f("n2", "Other bookmarks", b("n3", "L", "https://l.example/")))
	ours := tree(f("w1", "Bookmarks bar"), f("w2", "Other bookmarks"), f("w9", "Imported", b("w3", "L", "https://l.example/")))
	target, rep, err := Plan(base, ours, chromeTree(nil, []*store.Node{b("5", "L", "https://l.example/")}, nil), Merge)
	if err != nil {
		t.Fatal(err)
	}
	other := target.Root.Children[1]
	if len(rep.Removed) != 0 || len(other.Children) != 1 || other.Children[0].Title != "Imported" || other.Children[0].Children[0].ID != "5" {
		t.Fatalf("removed %v; Other holds %+v", titles(rep.Removed), other.Children)
	}
}

// Firefox's HTML export writes the menu's items at the top of the file. Written back to a Firefox profile, they stay
// in its menu.
func TestTopItemsOfAFirefoxExportStayInTheMenu(t *testing.T) {
	base := tree(b("h1", "M", "https://m.example/"), f("h2", "Bookmarks Toolbar", b("h3", "T", "https://t.example/")), f("h4", "Other Bookmarks"))
	ours := tree(b("h1", "M", "https://m.example/"), f("h2", "Bookmarks Toolbar", b("h3", "T renamed", "https://t.example/")), f("h4", "Other Bookmarks"))
	theirs := tree(f("ext-menu________", "Bookmarks Menu", b("ext-m1", "M", "https://m.example/")), f("ext-toolbar_____", "Bookmarks Toolbar", b("ext-t1", "T", "https://t.example/")), f("ext-unfiled_____", "Other Bookmarks"), f("ext-mobile______", "Mobile Bookmarks"))
	_, rep, err := Plan(base, ours, theirs, Merge)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Removed)+len(rep.Moved)+len(rep.Added) != 0 || len(rep.Renamed) != 1 {
		t.Fatalf("removed %v, moved %v, added %v, renamed %v; want the one rename", titles(rep.Removed), titles(rep.Moved), titles(rep.Added), titles(rep.Renamed))
	}
}

// Two top folders that both stand for the bar (an export merged from two browsers) are one bar: what both hold stays.
func TestTwoTopFoldersForOneRootAreOneRoot(t *testing.T) {
	base := tree(f("n1", "Bookmarks bar", b("n3", "X", "https://x.example/")), f("n2", "Other bookmarks"), f("n4", "Bookmarks Toolbar", b("n5", "Y", "https://y.example/")))
	_, rep, err := Plan(base, base, chromeTree([]*store.Node{b("5", "X", "https://x.example/"), b("6", "Y", "https://y.example/")}, nil, nil), Merge)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Removed)+len(rep.Added) != 0 {
		t.Fatalf("removed %v, added %v; want nothing", titles(rep.Removed), titles(rep.Added))
	}
}

// The browser moved a bookmark into Mobile bookmarks after the export. Merge keeps it there, once; replace keeps the
// cleanup's copy as a new bookmark beside Mobile's own. Either way no id appears twice.
func TestABookmarkMovedIntoMobileIsNotThereTwice(t *testing.T) {
	base := tree(f("n1", "Bookmarks bar", b("n3", "X", "https://x.example/")), f("n2", "Other bookmarks"))
	ours := tree(f("w1", "Bookmarks bar", b("w3", "X", "https://x.example/")), f("w2", "Other bookmarks"))
	theirs := func() store.Tree { return chromeTree(nil, nil, []*store.Node{b("5", "X", "https://x.example/")}) }
	target, rep, err := Plan(base, ours, theirs(), Merge)
	if err != nil {
		t.Fatal(err)
	}
	if len(target.Root.Children[0].Children) != 0 || rep.Empty() == false {
		t.Fatalf("merge: bar holds %+v; report %+v", target.Root.Children[0].Children, rep)
	}
	target, _, err = Plan(base, ours, theirs(), Replace)
	if err != nil {
		t.Fatal(err)
	}
	if err := target.Validate(); err != nil {
		t.Fatalf("replace: %v", err)
	}
}

// Only a move into Mobile made by the profile alone is taken silently. A bookmark the cleanup changed that is in
// Mobile (the cleanup moved it out, or renamed it while the profile moved it in) shows as a conflict: the preview
// says so rather than dropping the cleanup's change.
func TestACleanupChangeToABookmarkInMobileIsAConflict(t *testing.T) {
	cases := map[string]struct{ base, ours, theirs store.Tree }{
		"the cleanup moved it out of Mobile": {
			base:   tree(f("n1", "Bookmarks bar"), f("n2", "Other bookmarks"), f("n4", "Mobile bookmarks", b("n3", "X", "https://x.example/"))),
			ours:   tree(f("w1", "Bookmarks bar", b("w3", "X", "https://x.example/")), f("w2", "Other bookmarks")),
			theirs: chromeTree(nil, nil, []*store.Node{b("5", "X", "https://x.example/")}),
		},
		"the cleanup renamed it as the profile moved it into Mobile": {
			base:   tree(f("n1", "Bookmarks bar", b("n3", "X", "https://x.example/")), f("n2", "Other bookmarks")),
			ours:   tree(f("w1", "Bookmarks bar", b("w3", "X better", "https://x.example/")), f("w2", "Other bookmarks")),
			theirs: chromeTree(nil, nil, []*store.Node{b("5", "X", "https://x.example/")}),
		},
	}
	for name, c := range cases {
		_, rep, err := Plan(c.base, c.ours, c.theirs, Merge)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if len(rep.Conflicts) != 1 {
			t.Errorf("%s: conflicts %v, report empty %v; want the one conflict", name, titles(rep.Conflicts), rep.Empty())
		}
	}
}
