package mcpclients

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeClaude stands in for the claude command: it remembers what add-json and remove were told, and answers get the
// way the real one does (exit status 0 with the entry, or an error when there is none). It cannot do more than that.
type fakeClaude struct{ entries map[string]string }

func (f *fakeClaude) run(_ context.Context, _ string, args ...string) (string, error) {
	switch {
	case len(args) == 6 && args[1] == "add-json":
		f.entries[args[4]] = args[5]
		return "", nil
	case len(args) == 5 && args[1] == "remove":
		if _, ok := f.entries[args[4]]; !ok {
			return "No MCP server found", errors.New("exit status 1")
		}
		delete(f.entries, args[4])
		return "", nil
	case len(args) == 3 && args[1] == "get":
		e, ok := f.entries[args[2]]
		if !ok {
			return "No MCP server found", errors.New("exit status 1")
		}
		return e, nil
	}
	return "", errors.New("unexpected call: " + strings.Join(args, " "))
}

func setup(t *testing.T) (Options, *fakeClaude, string) {
	t.Helper()
	dir := t.TempDir()
	desk := filepath.Join(dir, "Claude", "claude_desktop_config.json")
	if err := os.MkdirAll(filepath.Dir(desk), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(desk, []byte(`{"preferences":{"keep":true},"mcpServers":{"other":{"command":"x"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	f := &fakeClaude{entries: map[string]string{}}
	clock := time.Date(2026, 11, 30, 14, 0, 0, 0, time.UTC)
	return Options{Exe: "/opt/bf/browser-foreman", FolderFile: filepath.Join(dir, "project", ".mcp.json"), DesktopFile: desk,
		Claude: "claude", Run: f.run, Now: func() time.Time { clock = clock.Add(time.Second); return clock }}, f, dir
}

func registered(st []Status) map[string]bool {
	m := map[string]bool{}
	for _, s := range st {
		m[s.Target] = s.Registered
	}
	return m
}

func TestRegisterStatusUnregisterInEveryPlace(t *testing.T) {
	ctx := context.Background()
	o, _, dir := setup(t)
	if got := registered(Statuses(ctx, o)); got[Folder] || got[Code] || got[Desktop] {
		t.Fatalf("nothing registered yet, got %v", got)
	}
	for _, target := range Targets {
		if got, err := Register(ctx, o, target, false); err != nil || got != "registered" {
			t.Fatalf("register %s: %q, %v", target, got, err)
		}
	}
	for _, s := range Statuses(ctx, o) {
		if !s.Registered || s.Writes || !s.Current {
			t.Errorf("%s: %+v, want registered, current, read-only", s.Target, s)
		}
	}
	// The desktop file kept what it had, and was copied before the change.
	var doc map[string]map[string]any
	b, _ := os.ReadFile(o.DesktopFile)
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	if doc["preferences"]["keep"] != true || doc["mcpServers"]["other"] == nil || doc["mcpServers"]["bookmarks"] == nil {
		t.Errorf("desktop config lost something or gained nothing: %s", b)
	}
	baks, _ := filepath.Glob(o.DesktopFile + ".bak-*")
	if len(baks) != 1 {
		t.Errorf("want one backup of the desktop config, got %v", baks)
	}
	if got, _ := Register(ctx, o, Desktop, false); got != "already registered" {
		t.Errorf("registering again: %q, want already registered", got)
	}
	// Writes: the entry turns them on, and status says so.
	if _, err := Register(ctx, o, Folder, true); err != nil {
		t.Fatal(err)
	}
	for _, s := range Statuses(ctx, o) {
		if s.Target == Folder && !s.Writes {
			t.Errorf("folder entry registered with writes reads %+v", s)
		}
	}
	for _, target := range Targets {
		if got, err := Unregister(ctx, o, target); err != nil || got != "removed" {
			t.Fatalf("unregister %s: %q, %v", target, got, err)
		}
	}
	if got := registered(Statuses(ctx, o)); got[Folder] || got[Code] || got[Desktop] {
		t.Fatalf("after unregistering, got %v", got)
	}
	b, _ = os.ReadFile(o.DesktopFile)
	if !strings.Contains(string(b), `"other"`) || strings.Contains(string(b), `"bookmarks"`) {
		t.Errorf("unregister removed the wrong entry: %s", b)
	}
	if got, _ := Unregister(ctx, o, Desktop); got != "not registered" {
		t.Errorf("unregistering again: %q", got)
	}
	_ = dir
}

func TestAStaleEntryIsNotCurrent(t *testing.T) {
	ctx := context.Background()
	o, _, _ := setup(t)
	if _, err := Register(ctx, o, Desktop, false); err != nil {
		t.Fatal(err)
	}
	o.Exe = "/somewhere/else/browser-foreman" // the program moved since it was registered
	for _, s := range Statuses(ctx, o) {
		if s.Target == Desktop && (!s.Registered || s.Current) {
			t.Errorf("an entry for another program should read registered but not current: %+v", s)
		}
	}
}

func TestABrokenConfigIsNeverOverwritten(t *testing.T) {
	ctx := context.Background()
	o, _, _ := setup(t)
	if err := os.WriteFile(o.DesktopFile, []byte(`{"mcpServers": [`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Register(ctx, o, Desktop, false); err == nil {
		t.Fatal("a desktop config that is not valid JSON was written over")
	}
	if b, _ := os.ReadFile(o.DesktopFile); string(b) != `{"mcpServers": [` {
		t.Errorf("the broken file was changed: %s", b)
	}
	if _, err := Register(ctx, o, "elsewhere", false); err == nil {
		t.Error("an unknown place was accepted")
	}
}

func TestNoClaudeCommandIsSaid(t *testing.T) {
	o, _, _ := setup(t)
	o.Claude, o.Run = "", nil
	t.Setenv("PATH", t.TempDir()) // no claude here
	st := status(context.Background(), o, Code)
	if st.Registered || !strings.Contains(st.Error, "not installed") {
		t.Errorf("with no claude command: %+v", st)
	}
}
