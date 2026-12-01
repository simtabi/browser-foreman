package writeback

import (
	"testing"

	"github.com/simtabi/browser-foreman/src/internal/store"
)

// A Firefox extension sends its roots as menu, toolbar, unfiled, mobile, under fixed ids. They line up by those ids,
// not by Chromium's positions, so one rename in the toolbar plans one rename and nothing else.
func TestFirefoxRootsLineUpByTheirIDs(t *testing.T) {
	ff := func(toolbarTitle string) store.Tree {
		return tree(
			f("ext-menu________", "Bookmarks Menu", b("ext-m1", "M", "https://m.example/")),
			f("ext-toolbar_____", "Bookmarks Toolbar", b("ext-t1", toolbarTitle, "https://t.example/")),
			f("ext-unfiled_____", "Other Bookmarks", b("ext-u1", "U", "https://u.example/")),
			f("ext-mobile______", "Mobile Bookmarks"),
		)
	}
	base, ours := ff("T"), ff("T renamed")
	target, rep, err := Plan(base, ours, base, Merge)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Moved)+len(rep.Removed)+len(rep.Added) > 0 || len(rep.Renamed) != 1 || rep.Renamed[0].Title != "T renamed" {
		t.Fatalf("moved %v, removed %v, added %v, renamed %v; want the one rename", titles(rep.Moved), titles(rep.Removed), titles(rep.Added), titles(rep.Renamed))
	}
	var tops []string
	for _, c := range target.Root.Children {
		tops = append(tops, c.ID)
	}
	if want := "[ext-menu________ ext-toolbar_____ ext-unfiled_____ ext-mobile______]"; fmtList(tops) != want {
		t.Fatalf("target roots %v, want %s", tops, want)
	}
}

// Chrome lists an enterprise's managed bookmarks as a fourth root that nobody can change. It stays where it is, as
// it is, and is never copied into Other bookmarks.
func TestAManagedRootIsLeftAsTheBrowserHasIt(t *testing.T) {
	chrome := func(extra *store.Node) store.Tree {
		return tree(
			f("ext-1", "Bookmarks bar", b("ext-11", "A", "https://a.example/")),
			f("ext-2", "Other bookmarks"),
			f("ext-3", "Mobile bookmarks"),
			extra,
		)
	}
	managed := func() *store.Node {
		return f("ext-4", "Managed bookmarks", b("ext-41", "Intranet", "https://intranet.example/"))
	}
	base := chrome(managed())
	ours := chrome(managed())
	ours.Root.Children[0].Children[0].Title = "A renamed"
	target, rep, err := Plan(base, ours, chrome(managed()), Merge)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Moved)+len(rep.Removed)+len(rep.Added) > 0 || len(rep.Renamed) != 1 {
		t.Fatalf("moved %v, removed %v, added %v, renamed %v; want the one rename", titles(rep.Moved), titles(rep.Removed), titles(rep.Added), titles(rep.Renamed))
	}
	if n := len(target.Root.Children); n != 4 || target.Root.Children[3].ID != "ext-4" || target.Root.Children[3].Children[0].ID != "ext-41" {
		t.Fatalf("the managed root is not the fourth root, unchanged: %d roots", n)
	}
}

func fmtList(xs []string) string {
	s := "["
	for i, x := range xs {
		if i > 0 {
			s += " "
		}
		s += x
	}
	return s + "]"
}
