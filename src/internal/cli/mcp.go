package cli

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"

	"github.com/simtabi/browser-foreman/src/internal/config"
	"github.com/simtabi/browser-foreman/src/internal/mcpclients"
	"github.com/simtabi/browser-foreman/src/internal/mcpserver"
	"github.com/simtabi/browser-foreman/src/internal/store"
	"github.com/simtabi/browser-foreman/src/internal/version"
)

// mcpCmd serves the Model Context Protocol on stdio, for the AI assistant that starts it. It talks to the running
// server with a token or, when none answers, to the store in-process, so it is off until the configuration turns it on
// (mcp.enabled), and read-only until writes are turned on too (mcp.writes).
func mcpCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use: "mcp", Short: "Serve bookmarks and tabs to an AI assistant over MCP, on stdio (off unless mcp.enabled)",
		Long: "Started by an AI assistant (Claude Code, Claude Desktop…) as an MCP server. It reads and changes workspaces through the\n" +
			"running server; when none answers at the configured address, it opens the store itself and runs the same API in-process,\n" +
			"on no port. Off unless mcp.enabled (or BROFO_MCP=1); the tools that change bookmarks appear only with mcp.writes (or\n" +
			"BROFO_MCP_WRITES=1). For a running server the token is BROFO_TOKEN, or in local mode the configured API token.",
		RunE: func(cmd *cobra.Command, _ []string) error {
			_, c, err := load()
			if err != nil {
				return err
			}
			if !c.MCP.Enabled {
				return errors.New("MCP is off: set \"mcp\": {\"enabled\": true} in the configuration, or BROFO_MCP=1")
			}
			ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			var a *mcpserver.API
			if addr := serverAddr(ctx, c); answers(ctx, addr) {
				c.Server.Addr = addr
				token := os.Getenv("BROFO_TOKEN")
				if token == "" && c.Server.Mode == config.ModeLocal {
					token = c.APIToken
				}
				if token == "" {
					return errors.New("no token: make one with `browser-foreman token create` and pass it as BROFO_TOKEN")
				}
				a = mcpserver.NewAPI("http://"+c.Server.Addr, token)
			} else {
				data, err := store.Open(c.Storage.Driver, c.Storage.Path, c.Storage.DSN)
				if err != nil {
					return err
				}
				defer data.Close()
				// Reachable only from this process: local mode, with a token made now and kept in memory.
				b := make([]byte, 32)
				if _, err := rand.Read(b); err != nil {
					return err
				}
				token := hex.EncodeToString(b)
				c.Server.Mode, c.APIToken = config.ModeLocal, token
				a = mcpserver.InProcess(newServer(c, data, time.Now).Handler(), c.Server.Addr, token)
				fmt.Fprintf(os.Stderr, "browser-foreman mcp: no server at %s, so the store at %s is served in-process\n", c.Server.Addr, c.Storage.Path)
			}
			clients := map[string]mcpserver.Scope{}
			for name, sc := range c.MCP.Clients {
				clients[name] = mcpserver.Scope{Writes: sc.Writes, Folders: sc.Folders}
			}
			live := mcpserver.NewLive(a, mcpserver.Options{Writes: c.MCP.Writes, Folders: c.MCP.Folders, Clients: clients, Version: version.Version})
			// mcp.writes is read again every few seconds, so turning it on or off in Settings (or the file) reaches a
			// running assistant without a restart; the client is told its tool list changed.
			go func() {
				for {
					select {
					case <-ctx.Done():
						return
					case <-time.After(3 * time.Second):
					}
					if _, now, err := load(); err == nil {
						live.SetWrites(now.MCP.Writes)
					}
				}
			}()
			return live.Server.Run(ctx, &mcp.StdioTransport{})
		},
	}
	cmd.AddCommand(mcpClientCmd("register"), mcpClientCmd("unregister"), mcpClientCmd("status"))
	return cmd
}

// mcpClientCmd registers this program's MCP server with Claude, removes it, or shows where it is registered: a
// project's .mcp.json, Claude Code for every folder, and the Claude desktop app (mcpclients).
func mcpClientCmd(verb string) *cobra.Command {
	var target, dir, name string
	var writes bool
	short := map[string]string{
		"register":   "Register this MCP server with Claude: a folder's .mcp.json, Claude Code, the desktop app (or all)",
		"unregister": "Remove this MCP server from Claude's configuration in one place, or all",
		"status":     "Show where this MCP server is registered with Claude",
	}[verb]
	cmd := &cobra.Command{
		Use: verb, Short: short, Args: cobra.NoArgs,
		Long: short + ".\nEach file is copied to <file>.bak-<time> before it changes, and only this server's entry (--name) is touched.\n" +
			"--writes registers it with BROFO_MCP_WRITES=1, so the assistant may change bookmarks whatever mcp.writes says.",
		RunE: func(cmd *cobra.Command, _ []string) error {
			o, err := mcpClientOptions(dir, name)
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			out := cmd.OutOrStdout()
			if verb == "status" {
				for _, s := range mcpclients.Statuses(ctx, o) {
					state := "not registered"
					switch {
					case s.Error != "":
						state = s.Error
					case s.Registered && !s.Current:
						state = "registered for another program (register again to point it here)"
					case s.Registered && s.Writes:
						state = "registered, changes always allowed"
					case s.Registered:
						state = "registered"
					}
					fmt.Fprintf(out, "%-8s %s\n         %s\n", s.Target, state, s.Where)
				}
				return nil
			}
			targets := []string{target}
			if target == "all" {
				targets = mcpclients.Targets
			}
			for _, t := range targets {
				var res string
				if verb == "register" {
					res, err = mcpclients.Register(ctx, o, t, writes)
				} else {
					res, err = mcpclients.Unregister(ctx, o, t)
				}
				if err != nil {
					return fmt.Errorf("%s: %w", t, err)
				}
				fmt.Fprintf(out, "%s: %s\n", t, res)
			}
			if verb == "register" && (target == "all" || target == mcpclients.Desktop) {
				fmt.Fprintln(out, "Restart the Claude desktop app to load it there.")
			}
			return nil
		},
	}
	if verb != "status" {
		cmd.Flags().StringVar(&target, "target", "all", "folder, code, desktop or all")
	}
	if verb == "register" {
		cmd.Flags().BoolVar(&writes, "writes", false, "let the assistant change bookmarks whatever mcp.writes says")
	}
	cmd.Flags().StringVar(&dir, "dir", "", "the project folder whose .mcp.json is meant (default: the current folder)")
	cmd.Flags().StringVar(&name, "name", "bookmarks", "the entry's name in Claude's configuration")
	return cmd
}

// mcpClientOptions are the places for this program: its own absolute path, and dir's .mcp.json.
func mcpClientOptions(dir, name string) (mcpclients.Options, error) {
	exe, err := os.Executable()
	if err != nil {
		return mcpclients.Options{}, err
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real
	}
	if dir == "" {
		if dir, err = os.Getwd(); err != nil {
			return mcpclients.Options{}, err
		}
	}
	if dir, err = filepath.Abs(dir); err != nil {
		return mcpclients.Options{}, err
	}
	return mcpclients.Options{Name: name, Exe: exe, FolderFile: filepath.Join(dir, ".mcp.json")}, nil
}
