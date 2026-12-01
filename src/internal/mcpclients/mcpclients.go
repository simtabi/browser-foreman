// Package mcpclients registers Browser Foreman's MCP server with Claude, and reports where it is registered, in three
// places:
//
//   - folder:  a project's .mcp.json, which Claude Code offers in sessions started in that folder (approved once);
//   - code:    Claude Code for every folder, through `claude mcp add-json --scope user`;
//   - desktop: the Claude desktop app's claude_desktop_config.json (the app reads it when it starts).
//
// Only the server's own entry (Name, "bookmarks" unless set) is added, replaced or removed: everything else in a file
// is kept, and a file is copied to <file>.bak-<time> before it is changed. Registering with writes adds
// BROFO_MCP_WRITES=1 to the entry's environment; without it the assistant can change bookmarks only while mcp.writes
// is on in the configuration.
package mcpclients

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/simtabi/browser-foreman/src/internal/atomicfile"
)

// The places an entry can go.
const (
	Folder  = "folder"
	Code    = "code"
	Desktop = "desktop"
)

// Targets lists them in the order they are shown.
var Targets = []string{Folder, Code, Desktop}

// Entry is what a client runs to start the server.
type Entry struct {
	Command string            `json:"command"`
	Args    []string          `json:"args"`
	Env     map[string]string `json:"env,omitempty"`
}

// Status says whether one place has the entry, and whether it is the one Register would write now.
type Status struct {
	Target     string `json:"target"`
	Registered bool   `json:"registered"`
	Writes     bool   `json:"writes"`  // the entry turns writes on whatever the configuration says
	Current    bool   `json:"current"` // it starts this program, in the shape Register writes
	Where      string `json:"where"`
	Error      string `json:"error,omitempty"`
}

// Options are the places and the program. Run and Now are seams for tests.
type Options struct {
	Name        string // the entry's key; "bookmarks" when empty
	Exe         string // the absolute path of browser-foreman
	FolderFile  string // the project's .mcp.json
	DesktopFile string // claude_desktop_config.json; DesktopConfig() when empty
	Claude      string // the claude command; looked up on PATH when empty
	Run         func(ctx context.Context, name string, args ...string) (string, error)
	Now         func() time.Time
}

func (o Options) name() string {
	if o.Name == "" {
		return "bookmarks"
	}
	return o.Name
}

func (o Options) now() time.Time {
	if o.Now == nil {
		return time.Now()
	}
	return o.Now()
}

func (o Options) desktopFile() string {
	if o.DesktopFile != "" {
		return o.DesktopFile
	}
	return DesktopConfig()
}

// DesktopConfig is where the Claude desktop app keeps its configuration on this system.
func DesktopConfig() string {
	home, _ := os.UserHomeDir()
	switch runtime.GOOS {
	case "darwin":
		return filepath.Join(home, "Library", "Application Support", "Claude", "claude_desktop_config.json")
	case "windows":
		if d := os.Getenv("APPDATA"); d != "" {
			return filepath.Join(d, "Claude", "claude_desktop_config.json")
		}
		return filepath.Join(home, "AppData", "Roaming", "Claude", "claude_desktop_config.json")
	default:
		if d := os.Getenv("XDG_CONFIG_HOME"); d != "" {
			return filepath.Join(d, "Claude", "claude_desktop_config.json")
		}
		return filepath.Join(home, ".config", "Claude", "claude_desktop_config.json")
	}
}

// EntryFor is the entry Register writes.
func (o Options) EntryFor(writes bool) Entry {
	e := Entry{Command: o.Exe, Args: []string{"mcp"}}
	if writes {
		e.Env = map[string]string{"BROFO_MCP_WRITES": "1"}
	}
	return e
}

func (o Options) run(ctx context.Context, args ...string) (string, error) {
	name := o.Claude
	if name == "" {
		p, err := exec.LookPath("claude")
		if err != nil {
			return "", errors.New("the claude command is not installed here (Claude Code)")
		}
		name = p
	}
	if o.Run != nil {
		return o.Run(ctx, name, args...)
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	out, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
	return string(out), err
}

// Register adds or replaces the entry in one place, and says what it did.
func Register(ctx context.Context, o Options, target string, writes bool) (string, error) {
	switch target {
	case Folder, Desktop:
		file := o.FolderFile
		if target == Desktop {
			file = o.desktopFile()
		}
		if file == "" {
			return "", errors.New("no folder given for .mcp.json")
		}
		return setInFile(file, o.name(), ptr(o.EntryFor(writes)), o.now())
	case Code:
		b, _ := json.Marshal(struct {
			Type string `json:"type"`
			Entry
		}{"stdio", o.EntryFor(writes)})
		_, _ = o.run(ctx, "mcp", "remove", "--scope", "user", o.name()) // replace, never add a second; absent is fine
		if out, err := o.run(ctx, "mcp", "add-json", "--scope", "user", o.name(), string(b)); err != nil {
			return "", fmt.Errorf("claude mcp add-json: %v: %s", err, strings.TrimSpace(out))
		}
		return "registered", nil
	}
	return "", fmt.Errorf("unknown place %q: folder, code or desktop", target)
}

// Unregister removes the entry from one place.
func Unregister(ctx context.Context, o Options, target string) (string, error) {
	switch target {
	case Folder, Desktop:
		file := o.FolderFile
		if target == Desktop {
			file = o.desktopFile()
		}
		if file == "" {
			return "", errors.New("no folder given for .mcp.json")
		}
		return setInFile(file, o.name(), nil, o.now())
	case Code:
		if _, err := o.run(ctx, "mcp", "remove", "--scope", "user", o.name()); err != nil {
			return "not registered", nil
		}
		return "removed", nil
	}
	return "", fmt.Errorf("unknown place %q: folder, code or desktop", target)
}

// Statuses reports every place.
func Statuses(ctx context.Context, o Options) []Status {
	out := make([]Status, 0, len(Targets))
	for _, t := range Targets {
		out = append(out, status(ctx, o, t))
	}
	return out
}

func status(ctx context.Context, o Options, target string) Status {
	s := Status{Target: target}
	if target == Code {
		s.Where = "Claude Code, every folder (claude mcp, user scope)"
		out, err := o.run(ctx, "mcp", "get", o.name())
		if err != nil {
			if strings.Contains(err.Error(), "not installed") {
				s.Error = err.Error()
			}
			return s
		}
		s.Registered = strings.Contains(out, o.Exe)
		s.Writes = strings.Contains(out, "BROFO_MCP_WRITES")
		s.Current = s.Registered
		return s
	}
	file := o.FolderFile
	if target == Desktop {
		file = o.desktopFile()
	}
	s.Where = file
	if file == "" {
		s.Error = "no folder given"
		return s
	}
	servers, _, err := read(file)
	if err != nil {
		s.Error = err.Error()
		return s
	}
	raw, ok := servers[o.name()]
	if !ok {
		return s
	}
	var e Entry
	s.Registered = true
	if json.Unmarshal(raw, &e) == nil {
		s.Writes = e.Env["BROFO_MCP_WRITES"] == "1"
		want := o.EntryFor(s.Writes)
		s.Current = e.Command == want.Command && strings.Join(e.Args, " ") == strings.Join(want.Args, " ")
	}
	return s
}

func ptr(e Entry) *Entry { return &e }

// read returns a config file's mcpServers and the whole document; a missing file is an empty one.
func read(file string) (map[string]json.RawMessage, map[string]json.RawMessage, error) {
	doc := map[string]json.RawMessage{}
	b, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return map[string]json.RawMessage{}, doc, nil
	}
	if err != nil {
		return nil, nil, err
	}
	if len(bytes.TrimSpace(b)) > 0 {
		if err := json.Unmarshal(b, &doc); err != nil {
			return nil, nil, fmt.Errorf("%s is not valid JSON: %v", file, err)
		}
	}
	servers := map[string]json.RawMessage{}
	if raw, ok := doc["mcpServers"]; ok && len(raw) > 0 && string(raw) != "null" {
		if err := json.Unmarshal(raw, &servers); err != nil {
			return nil, nil, fmt.Errorf("%s: mcpServers is not an object: %v", file, err)
		}
	}
	return servers, doc, nil
}

// setInFile puts e under name in the file's mcpServers, or removes it when e is nil, keeping everything else.
func setInFile(file, name string, e *Entry, now time.Time) (string, error) {
	servers, doc, err := read(file)
	if err != nil {
		return "", err
	}
	old, had := servers[name]
	if e == nil {
		if !had {
			return "not registered", nil
		}
		delete(servers, name)
	} else {
		b, _ := json.Marshal(e)
		if had && jsonEqual(old, b) {
			return "already registered", nil
		}
		servers[name] = b
	}
	sb, _ := json.Marshal(servers)
	doc["mcpServers"] = sb
	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return "", err
	}
	perm := os.FileMode(0o600)
	if st, err := os.Stat(file); err == nil {
		perm = st.Mode().Perm()
		prev, err := os.ReadFile(file)
		if err != nil {
			return "", err
		}
		if err := os.WriteFile(file+".bak-"+now.Format("20060102-150405"), prev, perm); err != nil {
			return "", fmt.Errorf("could not back up %s first, so it was not changed: %v", file, err)
		}
	} else if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return "", err
	}
	if err := atomicfile.Write(file, append(out, '\n'), perm); err != nil {
		return "", err
	}
	if e == nil {
		return "removed", nil
	}
	return "registered", nil
}

func jsonEqual(a, b []byte) bool {
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return false
	}
	xb, _ := json.Marshal(x)
	yb, _ := json.Marshal(y)
	return bytes.Equal(xb, yb)
}
