package writeback

import (
	"testing"

	"github.com/simtabi/browser-foreman/src/internal/importer"
	"github.com/simtabi/browser-foreman/src/internal/store"
)

// A German Firefox exports its roots with German titles. The importer keeps the titles and marks the toolbar and
// Other Bookmarks by their HTML attributes, so writing the export back to Firefox changes nothing.
func TestALocalisedFirefoxExportWritesBackToItsRoots(t *testing.T) {
	export := `<!DOCTYPE NETSCAPE-Bookmark-file-1>
<DL><p>
<DT><A HREF="https://m.example/">M</A>
<DT><H3 PERSONAL_TOOLBAR_FOLDER="true">Lesezeichen-Symbolleiste</H3>
<DL><p>
<DT><A HREF="https://t.example/">T</A>
</DL><p>
<DT><H3 UNFILED_BOOKMARKS_FOLDER="true">Weitere Lesezeichen</H3>
<DL><p>
<DT><A HREF="https://o.example/">O</A>
</DL><p>
</DL>`
	base, err := importer.ReadNetscape([]byte(export))
	if err != nil {
		t.Fatal(err)
	}
	if len(base.Root.Children) != 3 || base.Root.Children[1].Title != "Lesezeichen-Symbolleiste" {
		t.Fatalf("the import changed the roots' titles: %v", folderTitles(base.Root))
	}
	theirs := tree(
		f("ext-menu________", "Lesezeichen-Menü", b("ext-m1", "M", "https://m.example/")),
		f("ext-toolbar_____", "Lesezeichen-Symbolleiste", b("ext-t1", "T", "https://t.example/")),
		f("ext-unfiled_____", "Weitere Lesezeichen", b("ext-o1", "O", "https://o.example/")),
		f("ext-mobile______", "Mobile Lesezeichen"),
	)
	for _, mode := range []Mode{Merge, Replace} {
		target, rep, err := Plan(base, base, theirs, mode)
		if err != nil {
			t.Fatal(err)
		}
		if !rep.Empty() {
			t.Fatalf("%s: added %v, removed %v, moved %v; want no change", mode, titles(rep.Added), titles(rep.Removed), titles(rep.Moved))
		}
		if menu := target.Root.Children[0]; len(menu.Children) != 1 {
			t.Fatalf("%s: the menu holds %v", mode, folderTitles(menu))
		}
	}
}

// The same export written back to Chrome puts the toolbar's bookmarks in the bar.
func TestALocalisedExportFindsTheBarInChrome(t *testing.T) {
	base, err := importer.ReadNetscape([]byte(`<DL><p><DT><H3 PERSONAL_TOOLBAR_FOLDER="true">Lesezeichenleiste</H3><DL><p><DT><A HREF="https://t.example/">T</A></DL><p></DL>`))
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []Mode{Merge, Replace} {
		target, rep, err := Plan(base, base, chromeTree([]*store.Node{b("5", "T", "https://t.example/")}, nil, nil), mode)
		if err != nil {
			t.Fatal(err)
		}
		if bar := target.Root.Children[0]; !rep.Empty() || len(bar.Children) != 1 || bar.Children[0].ID != "5" {
			t.Fatalf("%s: the bar holds %v; report %+v", mode, folderTitles(bar), rep)
		}
	}
}
