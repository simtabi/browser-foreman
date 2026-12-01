package merge

import (
	"testing"

	"github.com/simtabi/browser-foreman/src/internal/store"
)

// A bookmarks HTML file's marked toolbar keeps the id the importer gave it when merged into a workspace, so write-back
// still finds it whatever its title's language.
func TestAMarkedToolbarKeepsItsIDWhenMerged(t *testing.T) {
	src := store.Tree{Root: &store.Node{ID: "root", Kind: store.KindFolder, Children: []*store.Node{
		{ID: store.BarFolderID, Kind: store.KindFolder, Title: "Lesezeichen-Symbolleiste", Children: []*store.Node{
			{ID: "n2", Kind: store.KindBookmark, Title: "T", URL: "https://t.example/"},
		}},
	}}}
	res, err := Merge(store.Tree{}, []Source{{Name: "a.html", Tree: src}, {Name: "b.html", Tree: src}}, false, 0)
	if err != nil {
		t.Fatal(err)
	}
	top := res.Tree.Root.Children
	if len(top) != 1 || top[0].ID != store.BarFolderID {
		t.Fatalf("top folders %+v; want the one toolbar with id %s", top, store.BarFolderID)
	}
	if err := res.Tree.Validate(); err != nil {
		t.Fatal(err)
	}
}
