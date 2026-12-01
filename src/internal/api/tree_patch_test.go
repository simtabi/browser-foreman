package api

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/simtabi/browser-foreman/src/internal/store"
)

// The seeded tree has 5 nodes: root, bar (Go, Dev) and other.
func TestPatchTreeSavesOnlyWhatChanged(t *testing.T) {
	s := seeded(t)
	h := s.Handler()
	// A description the page has no field for survives a patch that changes the bookmark.
	prev, _ := tree(t, h)
	prev.Root.Children[0].Children[0].Description = "The Go site"
	if _, err := s.Data.Commit(t.Context(), "main", 1, store.Change{Op: "edit", Summary: "described", Tree: prev}, s.Now()); err != nil {
		t.Fatal(err)
	}
	patch := func(body, ifMatch string) (int, string) {
		hdr := []string{"Content-Type", "application/json"}
		if ifMatch != "" {
			hdr = append(hdr, "If-Match", ifMatch)
		}
		w := send(h, "PATCH", "/api/v1/workspaces/main/tree", body, hdr...)
		return w.Code, w.Body.String()
	}
	// Rename Go, and move Dev to Other bookmarks: three records (go, bar, other), nothing else sent.
	body := `{"root":"root","count":5,"nodes":[` +
		`{"id":"go","kind":"bookmark","title":"Go home","url":"https://go.dev/"},` +
		`{"id":"bar","kind":"folder","title":"Bookmarks Bar","children":["go"]},` +
		`{"id":"other","kind":"folder","title":"Other bookmarks","children":["dev"]}]}`
	if code, out := patch(body, `"2"`); code != 201 || !strings.Contains(out, `"seq":3`) {
		t.Fatalf("patch: %d %s", code, out)
	}
	got, etag := tree(t, h)
	if etag != `"3"` || titles(got.Root) != "Bookmarks Bar(Go home) Other bookmarks(Dev())" {
		t.Fatalf("after the patch: %s %s", etag, titles(got.Root))
	}
	if d := got.Root.Children[0].Children[0].Description; d != "The Go site" {
		t.Fatalf("the description was lost: %q", d)
	}
	// A new bookmark is a new record plus its folder; the Trash, sent, replaces the stored one.
	body = `{"root":"root","count":6,"nodes":[{"id":"n1","kind":"bookmark","title":"New","url":"https://new.example/"},` +
		`{"id":"bar","kind":"folder","title":"Bookmarks Bar","children":["go","n1"]}],"trash":[]}`
	if code, out := patch(body, `"3"`); code != 201 {
		t.Fatalf("add: %d %s", code, out)
	}
	// Nothing changed: no entry.
	if code, out := patch(`{"root":"root","count":6,"nodes":[]}`, `"4"`); code != 200 || !strings.Contains(out, `"entry":null`) {
		t.Fatalf("an empty patch: %d %s", code, out)
	}
	for name, c := range map[string]struct {
		body, ifMatch string
		code          int
	}{
		"no If-Match":     {`{"root":"root","count":6,"nodes":[]}`, "", 428},
		"stale If-Match":  {`{"root":"root","count":6,"nodes":[]}`, `"2"`, 412},
		"wrong count":     {`{"root":"root","count":7,"nodes":[]}`, `"4"`, 422},
		"unknown child":   {`{"root":"root","count":6,"nodes":[{"id":"bar","kind":"folder","title":"Bookmarks Bar","children":["go","n1","ghost"]}]}`, `"4"`, 422},
		"twice in a tree": {`{"root":"root","count":6,"nodes":[{"id":"other","kind":"folder","title":"Other bookmarks","children":["dev","go"]}]}`, `"4"`, 422},
		"bookmark kids":   {`{"root":"root","count":6,"nodes":[{"id":"go","kind":"bookmark","title":"Go","children":["dev"]}]}`, `"4"`, 422},
		"unknown root":    {`{"root":"nope","count":6,"nodes":[]}`, `"4"`, 422},
		"bad JSON":        {`{`, `"4"`, 400},
	} {
		if code, out := patch(c.body, c.ifMatch); code != c.code {
			t.Errorf("%s: %d %s, want %d", name, code, out, c.code)
		}
	}
	if _, etag := tree(t, h); etag != `"4"` {
		t.Fatalf("a refused patch changed the workspace: %s", etag)
	}
}

// A patch and a whole-tree PUT of the same tree record the same tree and the same history summary.
func TestPatchTreeMatchesAWholeTreeSave(t *testing.T) {
	results := map[string]string{}
	for _, how := range []string{"PUT", "PATCH"} {
		h := seeded(t).Handler()
		prev, _ := tree(t, h)
		var body string
		if how == "PUT" {
			prev.Root.Children[0].Children[0].Title = "Go home"
			b, _ := json.Marshal(prev)
			body = string(b)
		} else {
			body = `{"root":"root","count":5,"nodes":[{"id":"go","kind":"bookmark","title":"Go home","url":"https://go.dev/"}]}`
		}
		w := send(h, how, "/api/v1/workspaces/main/tree", body, "If-Match", `"1"`, "Content-Type", "application/json")
		if w.Code != 201 {
			t.Fatalf("%s: %d %s", how, w.Code, w.Body)
		}
		var out struct {
			Entry store.Entry `json:"entry"`
		}
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		got, _ := tree(t, h)
		b, _ := json.Marshal(got)
		results[how] = out.Entry.Summary + " " + string(b)
	}
	if results["PUT"] != results["PATCH"] {
		t.Fatalf("PUT and PATCH differ:\n%s\n%s", results["PUT"], results["PATCH"])
	}
}
