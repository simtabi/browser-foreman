package writeback

import (
	"testing"

	"github.com/simtabi/browser-foreman/src/internal/store"
)

// Mobile bookmarks is the profile's own in both modes: the write never edits it, and nothing in it is written a second
// time elsewhere. A cleanup change that this overrides is a conflict the preview shows.

func count(n *store.Node, url string) int {
	c := 0
	for _, k := range n.Children {
		if k.URL == url {
			c++
		}
		c += count(k, url)
	}
	return c
}

func TestABookmarkInMobileIsWrittenOnceInBothModes(t *testing.T) {
	cases := map[string]struct {
		base, ours store.Tree
		conflicts  int
	}{
		"the profile moved it into Mobile": {
			base: tree(f("n1", "Bookmarks bar", b("n3", "X", "https://x.example/")), f("n2", "Other bookmarks")),
			ours: tree(f("w1", "Bookmarks bar", b("w3", "X", "https://x.example/")), f("w2", "Other bookmarks")),
		},
		"the cleanup moved it out of Mobile": {
			base:      tree(f("n1", "Bookmarks bar"), f("n2", "Other bookmarks"), f("n4", "Mobile bookmarks", b("n3", "X", "https://x.example/"))),
			ours:      tree(f("w1", "Bookmarks bar", b("w3", "X", "https://x.example/")), f("w2", "Other bookmarks")),
			conflicts: 1,
		},
	}
	for name, c := range cases {
		for _, mode := range []Mode{Merge, Replace} {
			target, rep, err := Plan(c.base, c.ours, chromeTree(nil, nil, []*store.Node{b("5", "X", "https://x.example/")}), mode)
			if err != nil {
				t.Fatalf("%s, %s: %v", name, mode, err)
			}
			if n := count(target.Root, "https://x.example/"); n != 1 || len(rep.Added) != 0 || len(rep.Conflicts) != c.conflicts || rep.DropNew != 0 {
				t.Errorf("%s, %s: X written %d times, added %v, conflicts %v; want once, nothing added, %d conflicts", name, mode, n, titles(rep.Added), titles(rep.Conflicts), c.conflicts)
			}
		}
	}
}

// A folder the profile moved into Mobile, or deleted, is not made again (empty, or with what it held).
func TestAFolderTheProfileMovedOrDeletedIsNotMadeAgain(t *testing.T) {
	base := tree(f("n1", "Bookmarks bar", f("n2", "F", b("n3", "X", "https://x.example/"))), f("n4", "Other bookmarks"))
	theirs := map[string]func() store.Tree{
		"moved into Mobile": func() store.Tree {
			return chromeTree(nil, nil, []*store.Node{f("4", "F", b("5", "X", "https://x.example/"))})
		},
		"deleted": func() store.Tree { return chromeTree(nil, nil, nil) },
	}
	for name, th := range theirs {
		for _, mode := range []Mode{Merge, Replace} {
			target, rep, err := Plan(base, base, th(), mode)
			if err != nil {
				t.Fatalf("%s, %s: %v", name, mode, err)
			}
			if len(rep.Added) != 0 || len(target.Root.Children[0].Children) != 0 {
				t.Errorf("%s, %s: added %v; the bar holds %d", name, mode, titles(rep.Added), len(target.Root.Children[0].Children))
			}
		}
	}
}
