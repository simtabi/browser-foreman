package api

import (
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/simtabi/browser-foreman/src/internal/importer"
	"github.com/simtabi/browser-foreman/src/internal/store"
)

// treeRecord is one node of a tree patch, its children named by id rather than held.
type treeRecord struct {
	ID       string   `json:"id"`
	Kind     string   `json:"kind"`
	Title    string   `json:"title"`
	URL      string   `json:"url,omitempty"`
	Note     string   `json:"note,omitempty"`
	Added    int64    `json:"added,omitempty"`
	Rating   int      `json:"rating,omitempty"`
	Tags     []string `json:"tags,omitempty"`
	Children []string `json:"children,omitempty"`
}

// treePatch is a save that carries only what changed since the head it names in If-Match: the nodes added or changed
// (a folder whose children changed order is changed), the root's id, the Trash when it changed, and how many nodes
// the whole tree holds, root included, as a check that both sides built the same tree.
type treePatch struct {
	Root  string            `json:"root"`
	Nodes []treeRecord      `json:"nodes"`
	Trash *[]*store.Trashed `json:"trash,omitempty"`
	Count int               `json:"count"`
}

// patchTree is putTree for a page that sends only what changed: the server rebuilds the whole tree from the stored
// one at the head the page saved against, then records it exactly as putTree would. If-Match is required. A patch
// that does not add up (a child that is in neither, a loop, another node count) answers 422, and the page sends the
// whole tree instead.
func (s *Server) patchTree(w http.ResponseWriter, r *http.Request) {
	x, ok := s.workspace(w, r)
	if !ok {
		return
	}
	saw, given, err := base(r, nil)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if !given {
		writeErr(w, http.StatusPreconditionRequired, "a tree patch needs If-Match: the head it was made against")
		return
	}
	if saw != x.Head {
		writeErr(w, http.StatusPreconditionFailed, fmt.Sprintf("the workspace is at %d now, not %d: reload and try again", x.Head, saw))
		return
	}
	var p treePatch
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, importer.MaxSize)).Decode(&p); err != nil {
		writeErr(w, 400, "bad JSON body: "+err.Error())
		return
	}
	prev, err := s.head(r, x)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	next, err := applyTreePatch(prev, p)
	if err != nil {
		writeErr(w, http.StatusUnprocessableEntity, "the patch does not fit the saved tree ("+err.Error()+"): send the whole tree")
		return
	}
	s.saveTree(w, r, x, saw, given, prev, next)
}

// applyTreePatch rebuilds the tree prev becomes under p. A node the patch does not name keeps everything it has in
// prev; one it names takes the patch's fields, and keeps prev's description, which the page has no field for.
func applyTreePatch(prev store.Tree, p treePatch) (store.Tree, error) {
	recs, desc := map[string]treeRecord{}, map[string]string{}
	var flat func(n *store.Node)
	flat = func(n *store.Node) {
		r := treeRecord{ID: n.ID, Kind: n.Kind, Title: n.Title, URL: n.URL, Note: n.Note, Added: n.Added, Rating: n.Rating, Tags: n.Tags}
		for _, c := range n.Children {
			r.Children = append(r.Children, c.ID)
			flat(c)
		}
		recs[n.ID], desc[n.ID] = r, n.Description
	}
	if prev.Root != nil {
		flat(prev.Root)
	}
	for _, r := range p.Nodes {
		if r.ID == "" {
			return store.Tree{}, fmt.Errorf("a node without an id")
		}
		if r.Kind != store.KindFolder && len(r.Children) > 0 {
			return store.Tree{}, fmt.Errorf("bookmark %s has children", r.ID)
		}
		recs[r.ID] = r
	}
	seen := map[string]bool{}
	var build func(id string) (*store.Node, error)
	build = func(id string) (*store.Node, error) {
		r, ok := recs[id]
		if !ok {
			return nil, fmt.Errorf("no node %s", id)
		}
		if seen[id] {
			return nil, fmt.Errorf("node %s is in the tree twice", id)
		}
		seen[id] = true
		n := &store.Node{ID: r.ID, Kind: r.Kind, Title: r.Title, URL: r.URL, Note: r.Note, Description: desc[r.ID], Added: r.Added, Rating: r.Rating, Tags: r.Tags}
		for _, c := range r.Children {
			child, err := build(c)
			if err != nil {
				return nil, err
			}
			n.Children = append(n.Children, child)
		}
		return n, nil
	}
	root, err := build(p.Root)
	if err != nil {
		return store.Tree{}, err
	}
	if len(seen) != p.Count {
		return store.Tree{}, fmt.Errorf("%d nodes, the page has %d", len(seen), p.Count)
	}
	next := store.Tree{Root: root, Trash: prev.Trash}
	if p.Trash != nil {
		next.Trash = *p.Trash
	}
	return next, nil
}
