package api

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/simtabi/browser-foreman/src/internal/store"
)

// Behaviour the 2026-11-30 audit found with no test of its own.

// Nothing merged: the duplicates download says so (404), rather than a file holding only its header row.
func TestDuplicatesCSVWithNothingMerged(t *testing.T) {
	h := seeded(t).Handler()
	if w := send(h, "GET", "/api/v1/workspaces/main/duplicates.csv", ""); w.Code != 404 || !strings.Contains(w.Body.String(), "no copies were merged") {
		t.Fatalf("nothing merged: %d %s", w.Code, w.Body)
	}
}

// A workspace in the workspace Trash answers 410 for its history too, as for every other route.
func TestHistoryOfADeletedWorkspaceIsGone(t *testing.T) {
	h := seeded(t).Handler()
	_ = send(h, "POST", "/api/v1/workspaces", `{"id":"other","name":"Other"}`)
	if w := send(h, "POST", "/api/v1/workspaces/other/delete", `{"confirm":"other"}`); w.Code != 200 {
		t.Fatalf("delete: %d %s", w.Code, w.Body)
	}
	if w := send(h, "GET", "/api/v1/workspaces/other/history", ""); w.Code != 410 {
		t.Fatalf("history of a deleted workspace: %d, want 410", w.Code)
	}
	if w := send(h, "GET", "/api/v1/workspaces/nope/history", ""); w.Code != 404 {
		t.Fatalf("history of no workspace: %d, want 404", w.Code)
	}
}

// Undo takes back a rollback like any other change.
func TestUndoTakesBackARollback(t *testing.T) {
	h := seeded(t).Handler()
	if w := send(h, "POST", "/api/v1/workspaces/main/trash", `{"ids":["go"]}`); w.Code != 201 {
		t.Fatalf("trash: %d %s", w.Code, w.Body)
	}
	if w := send(h, "POST", "/api/v1/workspaces/main/rollback", `{"to":1}`); w.Code != 201 {
		t.Fatalf("rollback: %d %s", w.Code, w.Body)
	}
	if tr, _ := tree(t, h); len(tr.Trash) != 0 {
		t.Fatal("rollback to 1 kept the Trash")
	}
	if w := send(h, "POST", "/api/v1/workspaces/main/undo", ""); w.Code != 201 {
		t.Fatalf("undo: %d %s", w.Code, w.Body)
	}
	if tr, _ := tree(t, h); len(tr.Trash) != 1 {
		t.Fatal("undo did not take the rollback back")
	}
}

// An export leaves the Trash out, in both formats.
func TestExportLeavesTheTrashOut(t *testing.T) {
	h := seeded(t).Handler()
	if w := send(h, "POST", "/api/v1/workspaces/main/trash", `{"ids":["go"]}`); w.Code != 201 {
		t.Fatalf("trash: %d %s", w.Code, w.Body)
	}
	for _, f := range []string{"html", "chrome"} {
		w := send(h, "GET", "/api/v1/workspaces/main/export?format="+f, "")
		if w.Code != 200 {
			t.Fatalf("%s export: %d %s", f, w.Code, w.Body)
		}
		if strings.Contains(w.Body.String(), "go.dev") {
			t.Errorf("%s export holds a bookmark that is in the Trash", f)
		}
	}
}

// A token with characters outside ASCII is refused, never a crash; a body with a negative length is refused too.
func TestOddTokensAndLengthsAreRefused(t *testing.T) {
	h := seeded(t).Handler()
	if w := send(h, "GET", "/api/v1/workspaces", "", "Authorization", "Bearer "+rand.Text()+"\u00e9\u2028"); w.Code != 401 && w.Code != 403 {
		t.Errorf("a non-ASCII token: %d", w.Code)
	}
	r := httptest.NewRequest("POST", "/api/v1/workspaces/main/trash", strings.NewReader(`{"ids":["go"]}`))
	r.Host = host
	r.Header.Set("Authorization", "Bearer "+apiTok)
	r.ContentLength = -5
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code >= 500 {
		t.Errorf("a negative Content-Length: %d", w.Code)
	}
	if tr, _ := tree(t, h); len(tr.Trash) > 1 {
		t.Error("a body with a negative length was applied twice")
	}
}

// A locked workspace refuses saved tabs as it refuses every other change.
func TestSaveLinksRefusedWhenLocked(t *testing.T) {
	h := seeded(t).Handler()
	if w := send(h, "PATCH", "/api/v1/workspaces/main", `{"locked":true}`); w.Code != 200 {
		t.Fatalf("lock: %d %s", w.Code, w.Body)
	}
	w := send(h, "POST", "/api/v1/workspaces/main/save-links", `{"links":[{"url":"https://example.com/","title":"Example"}]}`)
	if w.Code != 423 {
		t.Fatalf("save-links on a locked workspace: %d %s, want 423", w.Code, w.Body)
	}
}

// Every history entry says who made it, and a change sent by the MCP server says so too.
func TestHistoryEntriesSayWhoMadeThem(t *testing.T) {
	h := seeded(t).Handler()
	_ = send(h, "POST", "/api/v1/workspaces/main/trash", `{"ids":["go"]}`)
	_ = send(h, "POST", "/api/v1/workspaces/main/undo", "", "X-Brofo-Client", "mcp")
	var got struct {
		History []store.Entry `json:"history"`
	}
	w := send(h, "GET", "/api/v1/workspaces/main/history", "")
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || len(got.History) < 3 {
		t.Fatalf("history: %v %s", err, w.Body)
	}
	trash, undo := got.History[len(got.History)-2], got.History[len(got.History)-1]
	if trash.By == "" || strings.Contains(trash.By, "MCP") {
		t.Errorf("the page's change: by %q", trash.By)
	}
	if undo.Op != "undo" || undo.By != trash.By+" via MCP" {
		t.Errorf("the assistant's undo: %q by %q, want %q", undo.Op, undo.By, trash.By+" via MCP")
	}
}

// With writeback.enabled off, the API never writes into a browser, before it reads anything.
func TestWritebackSwitchedOffRefuses(t *testing.T) {
	s := seeded(t)
	s.Cfg.Writeback.Enabled = false
	w := send(s.Handler(), "POST", "/api/v1/writeback/apply", `{"workspace":"main","base":"export","browser":"Google Chrome","mode":"merge"}`)
	if w.Code != 403 || !strings.Contains(w.Body.String(), "switched off") {
		t.Fatalf("a write-back with the switch off: %d %s", w.Code, w.Body)
	}
}

// A snapshot saved while private pages were kept stops showing them once the owner turns that off.
func TestPrivatePagesHiddenOnceTheSettingIsOff(t *testing.T) {
	s := seeded(t)
	ctx := t.Context()
	doc := `{"at":"2026-11-30T10:00:00Z","browsers":[{"browser":"Google Chrome","running":true,"windows":[` +
		`{"index":0,"mode":"normal","tabs":[{"title":"Go","url":"https://go.dev/"}]},` +
		`{"index":1,"mode":"incognito","tabs":[{"title":"Secret","url":"https://private.example/"}]}]}]}`
	if err := s.Data.SaveTabs(ctx, store.TabSnapshot{ID: "kept", At: time.Now(), Reason: "manual", Windows: json.RawMessage(doc)}); err != nil {
		t.Fatal(err)
	}
	h := s.Handler()
	read := func() string { return send(h, "GET", "/api/v1/tabs/snapshots/kept", "").Body.String() }
	p, _ := store.LoadPrefs(ctx, s.Data)
	p.IncludeIncognito = true
	if err := store.SavePrefs(ctx, s.Data, p); err != nil {
		t.Fatal(err)
	}
	if got := read(); !strings.Contains(got, "private.example") {
		t.Fatalf("kept while the setting is on: %s", got)
	}
	p.IncludeIncognito = false
	_ = store.SavePrefs(ctx, s.Data, p)
	if got := read(); strings.Contains(got, "private.example") || !strings.Contains(got, "go.dev") || !strings.Contains(got, `"redacted":true`) {
		t.Fatalf("hidden once it is off: %s", got)
	}
}

// A restore saves everything as it was first, in the state folder, and says where.
func TestRestoreBacksUpFirst(t *testing.T) {
	s := seeded(t)
	s.ConfigPaths.State = t.TempDir()
	h := s.Handler()
	backup := send(h, "GET", "/api/v1/backup", "")
	if backup.Code != 200 {
		t.Fatalf("backup: %d", backup.Code)
	}
	w := send(h, "POST", "/api/v1/restore", backup.Body.String())
	var got struct {
		Backup string `json:"backup"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); w.Code != 200 || err != nil {
		t.Fatalf("restore: %d %s", w.Code, w.Body)
	}
	if filepath.Dir(got.Backup) != filepath.Join(s.ConfigPaths.State, "backups") {
		t.Fatalf("saved first at %q", got.Backup)
	}
	f, err := os.Open(got.Backup)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	b, err := ReadBackup(f)
	if err != nil || len(b.Workspaces) != 1 {
		t.Fatalf("the saved copy holds what was there before the restore (one workspace): %d %v", len(b.Workspaces), err)
	}
}

// A restore reads its file a piece at a time: the same result as decoding the whole document, unknown keys skipped,
// null lists and maps empty, and a cut-off file still yields the workspaces before the cut (Decode on the whole
// document would yield none, because it holds every byte before it parses any).
func TestBackupIsReadInPieces(t *testing.T) {
	s := seeded(t)
	h := s.Handler()
	_ = send(h, "POST", "/api/v1/workspaces", `{"id":"other","name":"Other"}`)
	w := send(h, "GET", "/api/v1/backup", "")
	whole, err := ReadBackup(bytes.NewReader(w.Body.Bytes()))
	if err != nil || len(whole.Workspaces) != 2 {
		t.Fatalf("read: %d workspaces, %v", len(whole.Workspaces), err)
	}
	plain, _ := json.Marshal(whole)
	var want store.Backup
	if err := json.Unmarshal(plain, &want); err != nil {
		t.Fatal(err)
	}
	a, _ := json.Marshal(want)
	if b, _ := json.Marshal(whole); !bytes.Equal(a, b) {
		t.Fatal("reading in pieces differs from decoding the whole document")
	}
	odd := `{"format":"` + whole.Format + `","version":1,"later":{"x":[1,2]},"workspaces":null,"trees":null,"links":null}`
	if b, err := ReadBackup(strings.NewReader(odd)); err != nil || b.Format != whole.Format || len(b.Workspaces) != 0 {
		t.Fatalf("unknown keys and nulls: %+v %v", b, err)
	}
	cut := plain[:bytes.Index(plain, []byte(`"workspace":{"id":"other"`))+5]
	got, err := decodeBackup(json.NewDecoder(bytes.NewReader(cut)))
	if err == nil || len(got.Workspaces) != 1 {
		t.Fatalf("a cut-off file: %d workspaces read before the cut, err %v", len(got.Workspaces), err)
	}
}

// Accounts mode with server.hosts answers its own names and loopback only; without it, any name, as before.
func TestAccountsModeAnswersItsConfiguredNames(t *testing.T) {
	s := accountsServer(t)
	h := s.Handler()
	at := func(host string) int {
		r := httptest.NewRequest("GET", "/api/v1/health", nil)
		r.Host = host
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	if got := at("rebound.example:8765"); got != 200 {
		t.Fatalf("no server.hosts: any name, as before: %d", got)
	}
	s.Cfg.Server.Hosts = []string{"bookmarks.example.com"}
	h = s.Handler()
	for host, want := range map[string]int{
		"bookmarks.example.com": 200, "BOOKMARKS.example.com:443": 200, "127.0.0.1:8765": 200, "localhost": 200, "[::1]:8765": 200,
		"rebound.example:8765": 403, "bookmarks.example.com.evil.test": 403,
	} {
		if got := at(host); got != want {
			t.Errorf("Host %s: %d, want %d", host, got, want)
		}
	}
}

// Archiving is undone by unarchiving: the workspace comes back to the list, with its bookmarks and history.
func TestUnarchiveBringsAWorkspaceBack(t *testing.T) {
	h := seeded(t).Handler()
	_ = send(h, "POST", "/api/v1/workspaces", `{"id":"other","name":"Other"}`)
	listed := func() bool {
		var got struct {
			Workspaces []store.Workspace `json:"workspaces"`
		}
		_ = json.Unmarshal(send(h, "GET", "/api/v1/workspaces", "").Body.Bytes(), &got)
		for _, w := range got.Workspaces {
			if w.ID == "main" {
				return !w.Archived
			}
		}
		return false
	}
	before := send(h, "GET", "/api/v1/workspaces/main/history", "").Body.String()
	if w := send(h, "PATCH", "/api/v1/workspaces/main", `{"archived":true}`); w.Code != 200 || listed() {
		t.Fatalf("archive: %d %s", w.Code, w.Body)
	}
	if w := send(h, "PATCH", "/api/v1/workspaces/main", `{"archived":false}`); w.Code != 200 || !listed() {
		t.Fatalf("unarchive: %d %s", w.Code, w.Body)
	}
	if after := send(h, "GET", "/api/v1/workspaces/main/history", "").Body.String(); after != before {
		t.Fatal("archiving and unarchiving changed the history")
	}
	if tr, _ := tree(t, h); tr.Root == nil {
		t.Fatal("unarchived workspace has no bookmarks")
	}
}
