package mcpserver

import (
	"context"
	"testing"
)

// A folder-scoped client takes only the jobs it may answer: a job it took and could not answer stayed claimed for
// the 15-minute lease, out of reach of the clients that could.
func TestAFolderScopedClientTakesOnlyJobsItMayAnswer(t *testing.T) {
	o := Options{Version: "test", Clients: map[string]Scope{"claude-code": {Writes: true, Folders: []string{"Bookmarks Bar/Dev"}}}}
	cs, a := serve(t, o, true, "claude-code")
	ctx := context.Background()
	for _, j := range []map[string]any{
		{"kind": "tag", "workspace": "main", "folder": "Bookmarks Bar", "apply": true},
		{"kind": "tag", "workspace": "main", "folder": "Bookmarks Bar/Dev", "apply": true},
	} {
		if err := a.do(ctx, "POST", "ai/jobs", j, nil); err != nil {
			t.Fatal(err)
		}
	}
	out, ok := call(t, cs, "next_ai_jobs", map[string]any{"max": 5})
	if !ok {
		t.Fatal(out)
	}
	jobs := out["untrusted_data"].(map[string]any)["jobs"].([]any)
	if len(jobs) != 1 || jobs[0].(map[string]any)["folder"] != "Bookmarks Bar/Dev" {
		t.Fatalf("took %v; want only the job inside Dev", jobs)
	}
	var list struct {
		Jobs []struct{ Folder, State string }
	}
	if err := a.get(ctx, "ai/jobs", &list); err != nil {
		t.Fatal(err)
	}
	for _, j := range list.Jobs {
		if j.Folder == "Bookmarks Bar" && j.State != "pending" {
			t.Fatalf("the job outside its folder is %s", j.State)
		}
	}
}

// The job it may answer is found however many newer jobs were made after it (the job list shows the newest 100).
func TestAFolderScopedClientFindsAnOldJob(t *testing.T) {
	o := Options{Version: "test", Clients: map[string]Scope{"claude-code": {Writes: true, Folders: []string{"Bookmarks Bar/Dev"}}}}
	cs, a := serve(t, o, true, "claude-code")
	ctx := context.Background()
	if err := a.do(ctx, "POST", "ai/jobs", map[string]any{"kind": "tag", "workspace": "main", "folder": "Bookmarks Bar/Dev", "apply": true}, nil); err != nil {
		t.Fatal(err)
	}
	for range 100 {
		if err := a.do(ctx, "POST", "ai/jobs", map[string]any{"kind": "tag", "workspace": "main", "folder": "Bookmarks Bar", "apply": true}, nil); err != nil {
			t.Fatal(err)
		}
	}
	out, ok := call(t, cs, "next_ai_jobs", map[string]any{})
	if !ok {
		t.Fatal(out)
	}
	if jobs := out["untrusted_data"].(map[string]any)["jobs"].([]any); len(jobs) != 1 || jobs[0].(map[string]any)["folder"] != "Bookmarks Bar/Dev" {
		t.Fatalf("took %d jobs; want the one inside Dev", len(jobs))
	}
}
