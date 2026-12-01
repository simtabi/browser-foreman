package writeback

import "testing"

// The cleanup merged two same-named folders into one, and the browser added a bookmark to the second after the
// export. The write keeps one Work folder, holding that new bookmark, rather than bringing the merged one back.
func TestAMergedDuplicateFolderStaysMerged(t *testing.T) {
	base := tree(f("n1", "Bookmarks Bar", f("n2", "Work", b("n3", "X", "https://x.example/")), f("n4", "Work", b("n5", "Y", "https://y.example/"))))
	ours := tree(f("w1", "Bookmarks Bar", f("w4", "Work", b("w3", "X", "https://x.example/"), b("w5", "Y", "https://y.example/"))))
	theirs := tree(f("1", "Bookmarks bar", f("2", "Work", b("3", "X", "https://x.example/")), f("4", "Work", b("5", "Y", "https://y.example/"), b("6", "Z", "https://z.example/"))), f("7", "Other bookmarks"), f("8", "Mobile bookmarks"))
	target, _, err := Plan(base, ours, theirs, Merge)
	if err != nil {
		t.Fatal(err)
	}
	var work []string
	for _, c := range target.Root.Children[0].Children {
		if c.Title == "Work" {
			for _, k := range c.Children {
				work = append(work, k.Title)
			}
			work = append(work, "|")
		}
	}
	if fmtList(work) != "[X Y Z |]" {
		t.Fatalf("Work folders in the target: %v; want one holding X, Y and Z", work)
	}
}

// Two copies of an address; the cleanup kept the second, and the browser then moved that copy into C. The move is
// the browser's own and survives the write.
func TestTheBrowsersMoveOfAKeptDuplicateSurvives(t *testing.T) {
	base := tree(f("n1", "Bookmarks Bar", f("a", "A", b("n3", "X", "https://x.example/")), f("bb", "B", b("n5", "X", "https://x.example/")), f("c", "C")))
	ours := tree(f("w1", "Bookmarks Bar", f("a", "A"), f("bb", "B", b("w5", "X", "https://x.example/")), f("c", "C")))
	theirs := tree(f("1", "Bookmarks bar", f("2", "A", b("3", "X", "https://x.example/")), f("4", "B"), f("9", "C", b("5", "X", "https://x.example/"))), f("7", "Other bookmarks"), f("8", "Mobile bookmarks"))
	target, _, err := Plan(base, ours, theirs, Merge)
	if err != nil {
		t.Fatal(err)
	}
	where := map[string]string{}
	for _, folder := range target.Root.Children[0].Children {
		for _, k := range folder.Children {
			where[k.URL+" "+k.ID] = folder.Title
		}
	}
	if len(where) != 1 || where["https://x.example/ 5"] != "C" {
		t.Fatalf("X in the target: %v; want the one copy, id 5, in C", where)
	}
}
