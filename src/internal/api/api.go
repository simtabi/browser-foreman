// Package api is Browser Foreman's HTTP server: the REST API under /api/v1, the event stream, and the web
// interface. Every route and the role it needs is declared in Handler; docs/tools/rest-api.md
// lists them.
//
// Who is asking: a person's API token (Authorization: Bearer brofo_…), a signed-in browser (the brofo_session cookie,
// with X-CSRF-Token on every change), or in local mode the configured BROFO_API_TOKEN, which acts as the owner. Every
// request must also come to a local Host (local mode) and, from a browser, from this server's own Origin.
package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	notifykit "github.com/simtabi/go-notifykit/src"

	"github.com/simtabi/browser-foreman/src/internal/ai"
	"github.com/simtabi/browser-foreman/src/internal/auth"
	"github.com/simtabi/browser-foreman/src/internal/browsers"
	"github.com/simtabi/browser-foreman/src/internal/config"
	"github.com/simtabi/browser-foreman/src/internal/events"
	"github.com/simtabi/browser-foreman/src/internal/linkcheck"
	"github.com/simtabi/browser-foreman/src/internal/mcpclients"
	"github.com/simtabi/browser-foreman/src/internal/media"
	"github.com/simtabi/browser-foreman/src/internal/store"
	"github.com/simtabi/browser-foreman/src/internal/tabs"
	"github.com/simtabi/browser-foreman/src/internal/version"
	"github.com/simtabi/browser-foreman/src/internal/webhooks"
)

// Server holds what the handlers need.
type Server struct {
	Cfg      config.Config
	Bus      *events.Bus
	Hooks    *webhooks.Store
	Dispatch *webhooks.Dispatcher
	Data     store.Store
	// Console, when set, is told what needs the owner's attention, such as an extension waiting to connect: serve
	// points it at its terminal, so a request is seen even with no page open.
	Console io.Writer
	// Listener, when set, is where Run serves (the caller bound it); otherwise Run listens on Cfg.Server.Addr.
	Listener net.Listener
	Limit    *auth.Limiter // failed sign-ins
	Now      func() time.Time
	UI       fs.FS // the web interface's files; nil: the ones embedded in the binary
	Checker  *linkcheck.Checker
	// WaybackAPI is where archive lookups go ("": linkcheck.WaybackAPI); tests point it at a fake.
	WaybackAPI string
	// GitHub asks GitHub's API about failing GitHub links after each run (linkcheck.GhCLI: the gh command, signed in);
	// nil skips it.
	GitHub linkcheck.GitHubAPI
	// StackExchangeAPI is where Stack Exchange questions are looked up ("": linkcheck.StackExchangeAPI).
	StackExchangeAPI string
	// MCPClients is where "MCP access" registers this program with Claude (mcpclients); nil: this program, in the real
	// places. Tests point it at temporary files and a stand-in claude command.
	MCPClients *mcpclients.Options
	Browsers   *browsers.Service
	Tabs       *tabs.Service
	// Media keeps site icons and page snapshots; Snapper takes snapshots (nil: the installed Chrome, found when asked).
	Media   media.Store
	Snapper *media.Snapper
	// ExtensionRoot is where the built extensions are (web/dist/extension); "" finds them beside the binary.
	ExtensionRoot string
	// AI answers AI jobs (tags, duplicate verdicts) as they are made; nil leaves them for an MCP client to take.
	// Read it through provider(): Settings can replace it while the server runs.
	AI     ai.Provider
	aiProv sync.RWMutex
	// NewAI makes the provider for an AI configuration, so a change in Settings applies without a restart.
	NewAI func(config.AI) ai.Provider
	// ConfigPaths and Getenv locate and read the configuration Settings edits; nil Getenv leaves Settings read-only.
	ConfigPaths config.Paths
	Getenv      func(string) string
	ai          aiState
	links       localLinks // one-time links that sign a browser in, in local mode
	// meta makes each change to a workspace's own record (rename, notes, lock, archive, Trash, restore, purge) one
	// step: they read the whole record and write it back, so two at once lost one change, a rename racing a delete
	// brought the workspace back out of the Trash, and two deletes could trash the last two workspaces.
	meta sync.Mutex
	// Notifier shows desktop notifications (a scheduled re-check's result); nil shows none.
	Notifier *notifykit.Notifier
	snaps    snapRunner
	ext      extState
	icons    iconCache
	// Deliveries is the webhook delivery log (the dispatcher's Log writes to it); nil: none kept.
	Deliveries *webhooks.Log
	checks     checkRunner
}

func contextWith(r *http.Request, p Principal) context.Context {
	return context.WithValue(r.Context(), ctxKey{}, p)
}

// Handler is the whole HTTP surface, wrapped in the security checks.
func (s *Server) Handler() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /api/v1/health", s.health)
	m.HandleFunc("GET /api/v1/version", s.versionInfo)
	m.HandleFunc("GET /api/v1/openapi.json", s.openAPI)
	// Each route names the least role it needs (store.RoleViewer < RoleEditor < RoleOwner).
	m.HandleFunc("POST /api/v1/auth/signin", s.signIn)
	m.HandleFunc("POST /api/v1/auth/signout", s.signOut)
	m.HandleFunc("GET /api/v1/auth/me", s.require(store.RoleViewer, s.me))
	m.HandleFunc("GET /api/v1/events", s.require(store.RoleViewer, s.stream))
	m.HandleFunc("GET /api/v1/tokens", s.require(store.RoleViewer, s.listTokens))
	m.HandleFunc("POST /api/v1/tokens", s.require(store.RoleViewer, s.createToken))
	m.HandleFunc("DELETE /api/v1/tokens/{id}", s.require(store.RoleViewer, s.revokeToken))
	m.HandleFunc("GET /api/v1/users", s.require(store.RoleOwner, s.listUsers))
	m.HandleFunc("POST /api/v1/users", s.require(store.RoleOwner, s.addUser))
	m.HandleFunc("PATCH /api/v1/users/{name}", s.require(store.RoleOwner, s.updateUser))
	m.HandleFunc("DELETE /api/v1/users/{name}", s.require(store.RoleOwner, s.deleteUser))
	m.HandleFunc("GET /api/v1/webhooks", s.require(store.RoleOwner, s.listHooks))
	m.HandleFunc("POST /api/v1/webhooks", s.require(store.RoleOwner, s.addHook))
	m.HandleFunc("DELETE /api/v1/webhooks/{id}", s.require(store.RoleOwner, s.removeHook))
	m.HandleFunc("POST /api/v1/webhooks/{id}/test", s.require(store.RoleOwner, s.testHook))
	m.HandleFunc("GET /api/v1/webhooks/deliveries", s.require(store.RoleOwner, s.listDeliveries))
	m.HandleFunc("GET /api/v1/workspaces", s.require(store.RoleViewer, s.listWorkspaces))
	m.HandleFunc("GET /api/v1/workspaces/{id}", s.require(store.RoleViewer, s.getWorkspace))
	m.HandleFunc("GET /api/v1/workspaces/{id}/history", s.require(store.RoleViewer, s.getHistory))
	m.HandleFunc("GET /api/v1/workspaces/{id}/trash", s.require(store.RoleViewer, s.getTrash))
	m.HandleFunc("GET /api/v1/workspaces/{id}/export", s.require(store.RoleViewer, s.exportWorkspace))
	m.HandleFunc("POST /api/v1/workspaces", s.require(store.RoleEditor, s.createWorkspace))
	m.HandleFunc("PATCH /api/v1/workspaces/{id}", s.require(store.RoleEditor, s.updateWorkspace))
	m.HandleFunc("POST /api/v1/workspaces/{id}/import", s.require(store.RoleEditor, s.importInto))
	m.HandleFunc("POST /api/v1/workspaces/{id}/sources", s.require(store.RoleEditor, s.addSources))
	m.HandleFunc("GET /api/v1/workspaces/{id}/duplicates.csv", s.require(store.RoleViewer, s.duplicatesCSV))
	m.HandleFunc("GET /api/v1/workspaces/{id}/duplicates", s.require(store.RoleViewer, s.findDuplicates))
	m.HandleFunc("POST /api/v1/workspaces/{id}/sort", s.require(store.RoleEditor, s.sortWorkspace))
	m.HandleFunc("GET /api/v1/workspaces/{id}/sources", s.require(store.RoleViewer, s.listSources))
	m.HandleFunc("GET /api/v1/profiles", s.require(store.RoleOwner, s.listProfiles))
	m.HandleFunc("GET /api/v1/history/access", s.require(store.RoleOwner, s.historyAccess))
	m.HandleFunc("POST /api/v1/history/access/open-settings", s.require(store.RoleOwner, s.openAccessSettings))
	m.HandleFunc("GET /api/v1/history", s.require(store.RoleOwner, s.searchHistory))
	m.HandleFunc("GET /api/v1/workspaces/{id}/opened", s.require(store.RoleOwner, s.opened))
	m.HandleFunc("GET /api/v1/workspaces/{id}/update", s.require(store.RoleViewer, s.updatePreview))
	m.HandleFunc("POST /api/v1/workspaces/{id}/update", s.require(store.RoleEditor, s.updateApply))
	m.HandleFunc("POST /api/v1/workspaces/{id}/save-links", s.require(store.RoleEditor, s.saveLinks))
	m.HandleFunc("POST /api/v1/workspaces/{id}/reset", s.require(store.RoleEditor, s.resetWorkspace))
	m.HandleFunc("POST /api/v1/workspaces/{id}/delete", s.require(store.RoleOwner, s.deleteWorkspace))
	m.HandleFunc("POST /api/v1/workspaces/{id}/restore", s.require(store.RoleOwner, s.restoreWorkspace))
	m.HandleFunc("POST /api/v1/workspaces/{id}/purge", s.require(store.RoleOwner, s.purgeWorkspace))
	m.HandleFunc("POST /api/v1/workspaces/{id}/changes", s.require(store.RoleEditor, s.postChanges))
	m.HandleFunc("PUT /api/v1/workspaces/{id}/tree", s.require(store.RoleEditor, s.putTree))
	m.HandleFunc("PATCH /api/v1/workspaces/{id}/tree", s.require(store.RoleEditor, s.patchTree))
	m.HandleFunc("POST /api/v1/workspaces/{id}/nodes", s.require(store.RoleEditor, s.createNode))
	m.HandleFunc("PATCH /api/v1/workspaces/{id}/nodes/{node}", s.require(store.RoleEditor, s.updateNode))
	m.HandleFunc("POST /api/v1/workspaces/{id}/move", s.require(store.RoleEditor, s.moveNodes))
	m.HandleFunc("POST /api/v1/workspaces/{id}/trash", s.require(store.RoleEditor, s.trashNodes))
	m.HandleFunc("POST /api/v1/workspaces/{id}/trash/restore", s.require(store.RoleEditor, s.restoreNodes))
	m.HandleFunc("DELETE /api/v1/workspaces/{id}/trash", s.require(store.RoleEditor, s.emptyTrash))
	m.HandleFunc("POST /api/v1/workspaces/{id}/undo", s.require(store.RoleEditor, s.undoRedo("undo")))
	m.HandleFunc("POST /api/v1/workspaces/{id}/redo", s.require(store.RoleEditor, s.undoRedo("redo")))
	m.HandleFunc("POST /api/v1/workspaces/{id}/rollback", s.require(store.RoleEditor, s.rollback))
	m.HandleFunc("GET /api/v1/workspaces/{id}/links", s.require(store.RoleViewer, s.getLinks))
	m.HandleFunc("GET /api/v1/linkchecks", s.require(store.RoleViewer, s.listChecks))
	m.HandleFunc("POST /api/v1/linkchecks", s.require(store.RoleEditor, s.startCheck))
	m.HandleFunc("GET /api/v1/linkchecks/{id}", s.require(store.RoleViewer, s.getCheck))
	m.HandleFunc("POST /api/v1/linkchecks/{id}/pause", s.require(store.RoleEditor, s.controlCheck("pause")))
	m.HandleFunc("POST /api/v1/linkchecks/{id}/resume", s.require(store.RoleEditor, s.controlCheck("resume")))
	m.HandleFunc("POST /api/v1/linkchecks/{id}/cancel", s.require(store.RoleEditor, s.controlCheck("cancel")))
	m.HandleFunc("GET /api/v1/backup", s.require(store.RoleOwner, s.backup))
	m.HandleFunc("POST /api/v1/restore", s.require(store.RoleOwner, s.restore))
	m.HandleFunc("GET /api/v1/settings", s.require(store.RoleOwner, s.settings))
	m.HandleFunc("GET /api/v1/mcp/clients", s.require(store.RoleOwner, s.mcpClients))
	m.HandleFunc("POST /api/v1/mcp/clients", s.require(store.RoleOwner, s.mcpClientsChange))
	m.HandleFunc("GET /api/v1/settings/fields", s.require(store.RoleOwner, s.settingsFields))
	m.HandleFunc("PUT /api/v1/settings", s.require(store.RoleOwner, s.saveSettings))
	m.HandleFunc("GET /api/v1/browsers", s.require(store.RoleViewer, s.listBrowsers))
	m.HandleFunc("GET /api/v1/browsers/icon", s.browserIcon)      // public: an <img> cannot send a token; guard refuses cross-site loads
	m.HandleFunc("GET /favicons/{name}", s.servePicture("icons")) // pictures for the page's <img>: see servePicture
	m.HandleFunc("GET /thumbs/{name}", s.servePicture("thumbs"))
	m.HandleFunc("POST /api/v1/snapshots", s.require(store.RoleEditor, s.startSnapshots))
	m.HandleFunc("GET /api/v1/snapshots/{id}", s.require(store.RoleViewer, s.getSnapshots))
	m.HandleFunc("POST /api/v1/snapshots/{id}/cancel", s.require(store.RoleEditor, s.cancelSnapshots))
	m.HandleFunc("POST /api/v1/open", s.require(store.RoleOwner, s.openLinks))
	m.HandleFunc("GET /api/v1/preferences", s.require(store.RoleViewer, s.getPrefs))
	m.HandleFunc("PUT /api/v1/preferences", s.require(store.RoleOwner, s.putPrefs))
	m.HandleFunc("GET /api/v1/tabs", s.require(store.RoleViewer, s.liveTabs))
	m.HandleFunc("GET /api/v1/tabs/snapshots", s.require(store.RoleViewer, s.listSnapshots))
	m.HandleFunc("GET /api/v1/tabs/timeline", s.require(store.RoleViewer, s.timeline))
	m.HandleFunc("GET /api/v1/tabs/stored", s.require(store.RoleViewer, s.tabsStored))
	m.HandleFunc("POST /api/v1/workspaces/{id}/open", s.require(store.RoleEditor, s.openWorkspace))
	m.HandleFunc("PUT /api/v1/workspaces/{id}/tabs", s.require(store.RoleOwner, s.setWorkspaceTabs))
	m.HandleFunc("POST /api/v1/tabs/ages", s.require(store.RoleViewer, s.ages))
	m.HandleFunc("POST /api/v1/tabs/snapshots", s.require(store.RoleEditor, s.takeSnapshot))
	m.HandleFunc("GET /api/v1/tabs/snapshots/{id}", s.require(store.RoleViewer, s.getSnapshot))
	m.HandleFunc("POST /api/v1/tabs/snapshots/delete", s.require(store.RoleOwner, s.deleteSnapshots))
	m.HandleFunc("POST /api/v1/tabs/purge", s.require(store.RoleOwner, s.purgeTabs))
	m.HandleFunc("GET /api/v1/tabs/notes", s.require(store.RoleViewer, s.listTabNotes))
	m.HandleFunc("PUT /api/v1/tabs/notes", s.require(store.RoleEditor, s.putTabNote))
	m.HandleFunc("POST /api/v1/tabs/snapshots/{id}/restore", s.require(store.RoleOwner, s.restoreSnapshot))
	m.HandleFunc("POST /api/v1/tabs/close", s.require(store.RoleOwner, s.closeTabs))
	m.HandleFunc("POST /api/v1/extension/pairings", s.require(store.RoleOwner, s.createPairing))
	m.HandleFunc("POST /api/v1/extension/pair", s.pair)
	m.HandleFunc("POST /api/v1/extension/requests", s.requestPairing)
	m.HandleFunc("POST /api/v1/extension/requests/{id}/poll", s.pollPairing)
	m.HandleFunc("GET /api/v1/extension/requests", s.require(store.RoleOwner, s.listPairingRequests))
	m.HandleFunc("POST /api/v1/extension/requests/{id}/approve", s.require(store.RoleOwner, s.answerPairing(true)))
	m.HandleFunc("POST /api/v1/extension/requests/{id}/deny", s.require(store.RoleOwner, s.answerPairing(false)))
	m.HandleFunc("GET /api/v1/extension/guide", s.require(store.RoleOwner, s.extensionGuide))
	m.HandleFunc("POST /api/v1/extension/setup", s.require(store.RoleOwner, s.openExtensionSetup))
	m.HandleFunc("GET /api/v1/extension/status", s.require(store.RoleViewer, s.extensionStatus))
	m.HandleFunc("POST /api/v1/extension/tabs", s.requireExtension(s.pushTabs))
	m.HandleFunc("POST /api/v1/extension/bookmarks", s.requireExtension(s.readBookmarks))
	m.HandleFunc("GET /api/v1/extension/commands", s.requireExtension(s.nextCommands))
	m.HandleFunc("POST /api/v1/extension/commands/{id}/done", s.requireExtension(s.commandDone))
	m.HandleFunc("POST /api/v1/extension/pages", s.requireExtension(s.savePage))
	m.HandleFunc("GET /api/v1/extension/link", s.requireExtension(s.pageLink))
	m.HandleFunc("POST /api/v1/extension/sync", s.requireExtension(s.syncBookmarks))
	m.HandleFunc("POST /api/v1/extension/sync/adopt", s.requireExtension(s.adoptBookmarks))
	m.HandleFunc("POST /api/v1/extension/commands", s.require(store.RoleOwner, s.queueCommand))
	m.HandleFunc("POST /api/v1/writeback/preview", s.require(store.RoleOwner, s.previewWriteback))
	m.HandleFunc("POST /api/v1/writeback/apply", s.require(store.RoleOwner, s.applyWriteback))
	m.HandleFunc("POST /api/v1/ai/jobs", s.require(store.RoleOwner, s.createAIJobs))
	m.HandleFunc("GET /api/v1/ai/jobs", s.require(store.RoleOwner, s.listAIJobs))
	m.HandleFunc("GET /api/v1/ai/models", s.require(store.RoleOwner, s.aiModels))
	m.HandleFunc("POST /api/v1/ai/jobs/next", s.require(store.RoleOwner, s.nextAIJobs))
	m.HandleFunc("POST /api/v1/ai/jobs/{id}/results", s.require(store.RoleOwner, s.submitAIResults))
	m.HandleFunc("GET /api/v1/extension/commands/{id}", s.require(store.RoleViewer, s.getCommand))
	m.HandleFunc("POST /api/v1/local/links", s.require(store.RoleOwner, s.createLocalLink))
	m.HandleFunc("GET /open/{code}", s.openLink)
	m.HandleFunc("GET /{$}", s.page)
	m.Handle("GET /assets/", s.assets())
	return s.guard(m)
}

// guard refuses requests aimed at this server through another name (DNS rebinding) and cross-site browser requests,
// and sets the security headers every response carries.
func (s *Server) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; frame-ancestors 'none'")
		if s.Cfg.Server.Mode == config.ModeLocal && !localHost(r.Host) {
			writeErr(w, http.StatusForbidden, "this server answers on localhost only")
			return
		}
		if s.Cfg.Server.Mode == config.ModeAccounts && !s.Cfg.Server.HostAllowed(r.Host) {
			writeErr(w, http.StatusForbidden, "this server answers to its configured names only (server.hosts)")
			return
		}
		// A browser extension may call in: it still needs a paired token (or a one-time code to pair).
		ext := extensionOrigin(r.Header.Get("Origin"))
		if o := r.Header.Get("Origin"); o != "" && !ext && o != "http://"+r.Host && o != "https://"+r.Host {
			writeErr(w, http.StatusForbidden, "requests from other sites are refused")
			return
		}
		// Browsers mark where a request comes from. A page on another site loading an image or script from here (which
		// sends no Origin) is refused too, so it cannot even learn what answers; following a link here still works.
		if !ext && r.Header.Get("Sec-Fetch-Site") == "cross-site" && r.Header.Get("Sec-Fetch-Mode") != "navigate" {
			writeErr(w, http.StatusForbidden, "requests from other sites are refused")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// extensionOrigin reports whether a request comes from a browser extension (Chromium, Firefox or Safari).
func extensionOrigin(o string) bool {
	for _, p := range []string{"chrome-extension://", "moz-extension://", "safari-web-extension://"} {
		if strings.HasPrefix(o, p) && len(o) > len(p) {
			return true
		}
	}
	return false
}

func localHost(hostport string) bool {
	host := hostport
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// health answers whether the server is up. In local mode (loopback only) it also says what it is, so a second
// `serve` or a client can tell a running Browser Foreman from another program on the port: its version and process.
func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	out := map[string]any{"ok": true}
	if s.Cfg.Server.Mode == config.ModeLocal {
		out["service"], out["version"], out["pid"] = "browser-foreman", version.Version, os.Getpid()
	}
	writeJSON(w, 200, out)
}

func (s *Server) versionInfo(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, 200, map[string]string{"version": version.Version, "commit": version.Commit, "date": version.Date})
}

func (s *Server) home(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(`<!doctype html><meta charset="utf-8"><title>Browser Foreman</title>
<body style="font:16px system-ui;margin:3rem;max-width:40rem"><h1>Browser Foreman</h1>
<p>The server is running. API: <code>/api/v1</code> · events: <code>/api/v1/events</code>.</p>
<p>This binary was built without the web interface. Build it with <code>make build</code> (which runs
<code>make web</code> first) to have it served here.</p></body>`))
}

// stream sends events as Server-Sent Events: first anything after Last-Event-ID still kept, then live ones, with a
// comment line every 15 seconds so proxies keep the connection open.
func (s *Server) stream(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, http.StatusInternalServerError, "streaming is not supported here")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	ch, stop := s.Bus.Subscribe(64)
	defer stop()
	if last, err := strconv.ParseUint(r.Header.Get("Last-Event-ID"), 10, 64); err == nil {
		missed, lost := s.Bus.Since(last)
		if lost {
			_, _ = w.Write([]byte(": some events were missed; reload the state\n\n"))
		}
		for _, e := range missed {
			_, _ = w.Write(e.SSE())
		}
	}
	_, _ = w.Write([]byte(": connected\n\n"))
	fl.Flush()
	tick := time.NewTicker(15 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case e, ok := <-ch:
			if !ok {
				return
			}
			_, _ = w.Write(e.SSE())
			fl.Flush()
		case <-tick.C:
			_, _ = w.Write([]byte(": ping\n\n"))
			fl.Flush()
		}
	}
}

type hookOut struct {
	ID      string    `json:"id"`
	URL     string    `json:"url"`
	Events  []string  `json:"events"`
	Created time.Time `json:"created"`
	Active  bool      `json:"active"`
}

func redact(x webhooks.Subscription) hookOut {
	return hookOut{ID: x.ID, URL: x.URL, Events: x.Events, Created: x.Created, Active: x.Active}
}

func (s *Server) listHooks(w http.ResponseWriter, _ *http.Request) {
	all, err := s.Hooks.List()
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	out := []hookOut{}
	for _, x := range all {
		out = append(out, redact(x))
	}
	writeJSON(w, 200, map[string]any{"webhooks": out})
}

func (s *Server) addHook(w http.ResponseWriter, r *http.Request) {
	var in struct {
		URL    string   `json:"url"`
		Events []string `json:"events"`
		Secret string   `json:"secret"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		writeErr(w, 400, "body must be {url, events, secret}: "+err.Error())
		return
	}
	sub, err := s.Hooks.Add(webhooks.Subscription{ID: newID(), URL: in.URL, Events: in.Events, Secret: in.Secret, Created: s.Now().UTC()})
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	// Only the id: a webhook's address is often a secret itself, and every viewer and every "*" webhook sees events.
	_, _ = s.Bus.Publish("webhook.created", map[string]string{"id": sub.ID})
	writeJSON(w, 201, redact(sub))
}

func (s *Server) removeHook(w http.ResponseWriter, r *http.Request) {
	ok, err := s.Hooks.Remove(r.PathValue("id"))
	switch {
	case err != nil:
		writeErr(w, 500, err.Error())
	case !ok:
		writeErr(w, 404, "no webhook with that id")
	default:
		_, _ = s.Bus.Publish("webhook.deleted", map[string]string{"id": r.PathValue("id")})
		w.WriteHeader(http.StatusNoContent)
	}
}

// testHook delivers a webhook.test event to one subscription now and answers with the delivery record.
// listDeliveries shows the latest deliveries, newest first: ?subscription=wh_… for one, ?limit= (default 100, at most
// 1000).
func (s *Server) listDeliveries(w http.ResponseWriter, r *http.Request) {
	if s.Deliveries == nil {
		writeJSON(w, 200, map[string]any{"deliveries": []webhooks.Delivery{}})
		return
	}
	limit := 100
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 1000 {
			writeErr(w, 400, "limit must be 1 to 1000")
			return
		}
		limit = n
	}
	out, err := s.Deliveries.Recent(r.URL.Query().Get("subscription"), limit)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"deliveries": out})
}

func (s *Server) testHook(w http.ResponseWriter, r *http.Request) {
	all, err := s.Hooks.List()
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	for _, x := range all {
		if x.ID != r.PathValue("id") {
			continue
		}
		e := events.Event{ID: 0, Type: "webhook.test", At: s.Now().UTC(), Data: json.RawMessage(`{"hello":"from browser-foreman"}`)}
		ctx, cancel := context.WithTimeout(r.Context(), s.Cfg.Webhooks.Timeout.Duration*time.Duration(s.Cfg.Webhooks.Attempts+1))
		defer cancel()
		writeJSON(w, 200, s.Dispatch.SendOne(ctx, x, e))
		return
	}
	writeErr(w, 404, "no webhook with that id")
}

// httpServer is the server Run listens with. A slow client cannot hold a connection open for ever: headers must
// arrive in 10 s, a whole request (up to a 256 MB backup) in 10 minutes, and an idle keep-alive closes after 2. There
// is no write timeout on purpose: the event stream, the extension's long poll and large exports write for longer.
func (s *Server) httpServer() *http.Server {
	return &http.Server{Addr: s.Cfg.Server.Addr, Handler: s.Handler(),
		ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 10 * time.Minute, IdleTimeout: 2 * time.Minute}
}

// clearTextWarning is what serve says when people will sign in over plain http from other computers: accounts mode on
// an address beyond this one, with no certificate and no trusted TLS proxy in front.
func (s *Server) clearTextWarning() string {
	sc := s.Cfg.Server
	host, _, _ := net.SplitHostPort(sc.Addr)
	ip := net.ParseIP(host)
	if sc.Mode != config.ModeAccounts || host == "localhost" || (ip != nil && ip.IsLoopback()) || sc.TLSCert != "" || len(sc.TrustedProxy) > 0 {
		return ""
	}
	return "Warning: accounts mode on " + sc.Addr + " serves plain http, so passwords and session cookies cross the network in clear text. Set server.tls_cert and server.tls_key, or put a TLS proxy in front and list it in server.trusted_proxy."
}

// Run serves until ctx ends, delivering every published event to the webhooks in the background.
func (s *Server) Run(ctx context.Context) error {
	ch, stop := s.Bus.Subscribe(256)
	defer stop()
	go s.Dispatch.Run(ctx, ch) // one queue per webhook: a dead receiver holds up only itself
	srv := s.httpServer()
	// Every request's context ends when shutdown starts, so the event stream and the extension's long poll return at
	// once instead of holding Shutdown for its whole timeout.
	base, stopRequests := context.WithCancel(context.Background())
	defer stopRequests()
	srv.BaseContext = func(net.Listener) context.Context { return base }
	srv.RegisterOnShutdown(stopRequests)
	cert, key := s.Cfg.Server.TLSCert, s.Cfg.Server.TLSKey
	if w := s.clearTextWarning(); w != "" && s.Console != nil {
		fmt.Fprintln(s.Console, w)
	}
	errc := make(chan error, 1)
	switch {
	case s.Listener != nil && cert != "": // bound by the caller, which handles a port already in use
		go func() { errc <- srv.ServeTLS(s.Listener, cert, key) }()
	case s.Listener != nil:
		go func() { errc <- srv.Serve(s.Listener) }()
	case cert != "":
		go func() { errc <- srv.ListenAndServeTLS(cert, key) }()
	default:
		go func() { errc <- srv.ListenAndServe() }()
	}
	_, _ = s.Bus.Publish("server.started", map[string]string{"addr": s.Cfg.Server.Addr, "version": version.Version})
	select {
	case <-ctx.Done():
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return srv.Shutdown(sctx)
	case err := <-errc:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}

type wsOut struct {
	store.Workspace
	Bookmarks int `json:"bookmarks"`
	Folders   int `json:"folders"`
}

func (s *Server) listWorkspaces(w http.ResponseWriter, r *http.Request) {
	all, err := s.Data.Workspaces(r.Context())
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	trash := r.URL.Query().Get("trash") == "1" // the workspace Trash instead of the workspaces in use
	out := []wsOut{}
	for _, x := range all {
		if x.Deleted.IsZero() == trash {
			continue
		}
		t, _, err := s.Data.State(r.Context(), x.ID, 0)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			writeErr(w, 500, err.Error())
			return
		}
		bm, fo := t.Count()
		out = append(out, wsOut{x, bm, fo})
	}
	writeJSON(w, 200, map[string]any{"workspaces": out})
}

func (s *Server) getWorkspace(w http.ResponseWriter, r *http.Request) {
	x, err := s.Data.Workspace(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeErr(w, 404, "no workspace with that id")
		return
	} else if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	at := 0
	if v := r.URL.Query().Get("at"); v != "" {
		if at, err = strconv.Atoi(v); err != nil || at < 1 {
			writeErr(w, 400, "at must be an entry number (1 or more)")
			return
		}
	}
	t, e, err := s.Data.State(r.Context(), x.ID, at)
	if errors.Is(err, store.ErrNotFound) {
		writeErr(w, 404, "no such entry")
		return
	} else if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	bm, fo := t.Count()
	h, err := s.Data.History(r.Context(), x.ID)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	w.Header().Set("ETag", strconv.Quote(strconv.Itoa(x.Head)))
	writeJSON(w, 200, map[string]any{"workspace": wsOut{x, bm, fo}, "entry": e, "tree": t, "can": canUndo(h)})
}

// canUndo names what undo and redo would act on (their entries' summaries), or null when there is nothing.
func canUndo(h []store.Entry) map[string]any {
	undo, redo := store.Stacks(h)
	out := map[string]any{"undo": nil, "redo": nil}
	if len(undo) > 1 {
		out["undo"] = h[undo[len(undo)-1]-1].Summary
	}
	if len(redo) > 0 {
		out["redo"] = h[redo[len(redo)-1]-1].Summary
	}
	return out
}

func (s *Server) getHistory(w http.ResponseWriter, r *http.Request) {
	// A workspace in the workspace Trash answers 410 here as on every other route (workspace()).
	if _, ok := s.workspace(w, r); !ok {
		return
	}
	h, err := s.Data.History(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeErr(w, 404, "no workspace with that id")
		return
	} else if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if h == nil {
		h = []store.Entry{}
	}
	writeJSON(w, 200, map[string]any{"history": h})
}

func newID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return "wh_" + hex.EncodeToString(b)
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}
