package api

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/simtabi/browser-foreman/src/internal/mcpclients"
)

// MCP access registers this program with Claude through the API, only ever in the places the server was given: here a
// temporary desktop config, a temporary project folder and a stand-in claude command.
func TestMCPClientsRegisterAndReport(t *testing.T) {
	s := newServer(t, apiTok)
	dir := t.TempDir()
	desk := filepath.Join(dir, "claude_desktop_config.json")
	if err := os.WriteFile(desk, []byte(`{"preferences":{"keep":true}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	user := map[string]string{}
	s.MCPClients = &mcpclients.Options{Exe: "/opt/bf/browser-foreman", DesktopFile: desk, Claude: "claude",
		Run: func(_ context.Context, _ string, args ...string) (string, error) {
			switch args[1] {
			case "add-json":
				user[args[4]] = args[5]
			case "remove":
				if _, ok := user[args[4]]; !ok {
					return "", errors.New("exit status 1")
				}
				delete(user, args[4])
			case "get":
				if e, ok := user[args[2]]; ok {
					return e, nil
				}
				return "", errors.New("exit status 1")
			}
			return "", nil
		}}
	h := s.Handler()
	project := t.TempDir()

	read := func() map[string]bool {
		w := send(h, "GET", "/api/v1/mcp/clients?dir="+project, "")
		if w.Code != 200 {
			t.Fatalf("status: %d %s", w.Code, w.Body)
		}
		var got struct {
			Places []mcpclients.Status `json:"places"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		m := map[string]bool{}
		for _, p := range got.Places {
			m[p.Target] = p.Registered
		}
		return m
	}
	if got := read(); got["folder"] || got["code"] || got["desktop"] {
		t.Fatalf("nothing registered yet: %v", got)
	}
	for _, target := range []string{"folder", "code", "desktop"} {
		w := send(h, "POST", "/api/v1/mcp/clients", `{"target":"`+target+`","action":"register","dir":"`+project+`"}`, "Content-Type", "application/json")
		if w.Code != 200 {
			t.Fatalf("register %s: %d %s", target, w.Code, w.Body)
		}
	}
	if got := read(); !got["folder"] || !got["code"] || !got["desktop"] {
		t.Fatalf("all three registered: %v", got)
	}
	if b, _ := os.ReadFile(desk); !strings.Contains(string(b), `"keep": true`) {
		t.Errorf("the desktop config lost its own settings: %s", b)
	}
	if _, err := os.Stat(filepath.Join(project, ".mcp.json")); err != nil {
		t.Errorf("no .mcp.json in the project folder: %v", err)
	}
	w := send(h, "POST", "/api/v1/mcp/clients", `{"target":"desktop","action":"unregister"}`, "Content-Type", "application/json")
	if w.Code != 200 || read()["desktop"] {
		t.Errorf("unregister desktop: %d %s", w.Code, w.Body)
	}
	for body, why := range map[string]string{
		`{"target":"folder","action":"register","dir":"relative/path"}`:   "a relative folder",
		`{"target":"folder","action":"register","dir":"/no/such/folder"}`: "a folder that does not exist",
		`{"target":"elsewhere","action":"register"}`:                      "an unknown place",
		`{"target":"desktop","action":"delete"}`:                          "an unknown action",
	} {
		if w := send(h, "POST", "/api/v1/mcp/clients", body, "Content-Type", "application/json"); w.Code != 400 {
			t.Errorf("%s: %d, want 400", why, w.Code)
		}
	}
	// Owner only: without the token there is no answer at all.
	r := send(h, "GET", "/api/v1/mcp/clients", "", "Authorization", "")
	if r.Code != 401 && r.Code != 403 {
		t.Errorf("without a token: %d", r.Code)
	}
}
