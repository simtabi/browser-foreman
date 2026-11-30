package mcpserver

import (
	"testing"

	"github.com/simtabi/browser-foreman/src/internal/store"
)

// A "/" in a title is part of that one title, not a step down: a top-level folder named "Work/Notes" must not count
// as inside a "Work" scope, which would let a client limited to Work write there.
func TestASlashInATitleDoesNotReachIntoAScope(t *testing.T) {
	tr := store.Tree{Root: &store.Node{ID: "root", Kind: store.KindFolder, Children: []*store.Node{
		{ID: "work", Kind: store.KindFolder, Title: "Work", Children: []*store.Node{
			{ID: "in", Kind: store.KindBookmark, Title: "Inside", URL: "https://a.example/"}}},
		{ID: "fake", Kind: store.KindFolder, Title: "Work/Notes", Children: []*store.Node{
			{ID: "out", Kind: store.KindBookmark, Title: "Outside", URL: "https://b.example/"}}},
	}}}
	at := paths(tr)
	scope := []string{"Work"}
	if !inside(at["in"], scope) {
		t.Fatalf("a bookmark inside Work is outside its scope: %q", at["in"])
	}
	if inside(at["fake"], scope) || inside(at["out"], scope) {
		t.Fatalf("a folder titled Work/Notes counts as inside Work: %q %q", at["fake"], at["out"])
	}
	if at["fake"] != "Work%2FNotes" {
		t.Fatalf("path %q", at["fake"])
	}
}

// A path writes "/" inside a title as %2F and "%" as %25, everywhere: a folder titled "CI/CD" is found and scoped by
// "Bar/CI%2FCD", and a scope written with a bare "%" ("100% Done") still means the folder of that title.
func TestPathsWriteSlashAndPercentOneWay(t *testing.T) {
	root := &store.Node{ID: "root", Kind: store.KindFolder, Children: []*store.Node{
		{ID: "bar", Kind: store.KindFolder, Title: "Bar", Children: []*store.Node{
			{ID: "ci", Kind: store.KindFolder, Title: "CI/CD"},
			{ID: "pct", Kind: store.KindFolder, Title: "100% Done", Children: []*store.Node{
				{ID: "x", Kind: store.KindBookmark, Title: "X", URL: "https://x.example/"}}},
		}},
	}}
	if f, err := folderAt(root, "Bar/CI%2FCD"); err != nil || f.ID != "ci" {
		t.Fatalf("the folder titled CI/CD: %v %v", f, err)
	}
	if f, err := folderAt(root, "Bar/100% Done"); err != nil || f.ID != "pct" {
		t.Fatalf("the folder titled 100%% Done, written with a bare %%: %v %v", f, err)
	}
	at := paths(store.Tree{Root: root})
	if !inside(at["x"], []string{"Bar/100% Done"}) || !inside(at["ci"], []string{"Bar/CI%2FCD"}) {
		t.Fatalf("scopes do not match the paths %q %q", at["x"], at["ci"])
	}
	if inside(at["ci"], []string{"Bar/CI"}) {
		t.Fatal("CI/CD counts as inside a CI scope")
	}
}
