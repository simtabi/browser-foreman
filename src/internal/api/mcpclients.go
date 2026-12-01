package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"

	"github.com/simtabi/browser-foreman/src/internal/mcpclients"
)

// mcpOptions are the places "MCP access" works on: this program, the given project folder's .mcp.json, Claude Code
// and the desktop app (mcpclients), or what the server was given (tests).
func (s *Server) mcpOptions(dir string) (mcpclients.Options, error) {
	var o mcpclients.Options
	if s.MCPClients != nil {
		o = *s.MCPClients
	} else {
		exe, err := os.Executable()
		if err != nil {
			return o, err
		}
		if real, err := filepath.EvalSymlinks(exe); err == nil {
			exe = real
		}
		o.Exe = exe
	}
	if dir != "" {
		if !filepath.IsAbs(dir) {
			return o, errors.New("the project folder must be a full path")
		}
		if st, err := os.Stat(dir); err != nil || !st.IsDir() {
			return o, errors.New("no folder at " + dir)
		}
		o.FolderFile = filepath.Join(filepath.Clean(dir), ".mcp.json")
	}
	return o, nil
}

// mcpClients reports where this program's MCP server is registered with Claude, and the settings that decide what it
// may do once started. ?dir= names the project folder whose .mcp.json is meant.
func (s *Server) mcpClients(w http.ResponseWriter, r *http.Request) {
	o, err := s.mcpOptions(r.URL.Query().Get("dir"))
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{
		"places":  mcpclients.Statuses(r.Context(), o),
		"program": o.Exe,
		"name":    "bookmarks",
		"enabled": s.Cfg.MCP.Enabled,
		"writes":  s.Cfg.MCP.Writes,
	})
}

// mcpClientsChange registers or unregisters it in one place: {"target", "action": "register"|"unregister", "writes",
// "dir"}. Each file is copied before it changes, and only this server's entry is touched (mcpclients).
func (s *Server) mcpClientsChange(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Target string `json:"target"`
		Action string `json:"action"`
		Writes bool   `json:"writes"`
		Dir    string `json:"dir"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<16)
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, 400, "bad JSON: "+err.Error())
		return
	}
	o, err := s.mcpOptions(in.Dir)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	var res string
	switch in.Action {
	case "register":
		res, err = mcpclients.Register(r.Context(), o, in.Target, in.Writes)
	case "unregister":
		res, err = mcpclients.Unregister(r.Context(), o, in.Target)
	default:
		writeErr(w, 400, `action is "register" or "unregister"`)
		return
	}
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"result": res, "places": mcpclients.Statuses(r.Context(), o)})
}
