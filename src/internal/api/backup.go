package api

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"

	"github.com/simtabi/browser-foreman/src/internal/atomicfile"
	"github.com/simtabi/browser-foreman/src/internal/store"
)

// maxBackup is the largest backup the server reads back.
const maxBackup = 256 << 20

// backup downloads every workspace with its whole history, and the link results, as gzipped JSON. Accounts, tokens
// and webhook secrets are not in it (see store.Backup).
func (s *Server) backup(w http.ResponseWriter, r *http.Request) {
	b, err := store.MakeBackup(r.Context(), s.Data, s.Now())
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	body, err := gzipBackup(b)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	name := "browser-foreman-backup-" + s.Now().UTC().Format("2006-01-02_150405") + ".json.gz"
	w.Header().Set("Content-Type", "application/gzip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'")
	_, _ = s.Bus.Publish("backup.created", map[string]any{"workspaces": len(b.Workspaces), "trees": len(b.Trees), "links": len(b.Links)})
	_, _ = w.Write(body)
}

// gzipBackup is a backup as the download carries it: gzipped JSON.
func gzipBackup(b store.Backup) ([]byte, error) {
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if err := json.NewEncoder(zw).Encode(b); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// backupFirst saves everything as it is now to <state>/backups/before-restore-<time>.json.gz before a restore, and
// returns the file's path; "" when the server has no state folder (tests that set none). A restore that cannot be
// backed up first does not run.
func (s *Server) backupFirst(ctx context.Context) (string, error) {
	if s.ConfigPaths.State == "" {
		return "", nil
	}
	b, err := store.MakeBackup(ctx, s.Data, s.Now())
	if err != nil {
		return "", err
	}
	body, err := gzipBackup(b)
	if err != nil {
		return "", err
	}
	dir := filepath.Join(s.ConfigPaths.State, "backups")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	path := filepath.Join(dir, "before-restore-"+s.Now().UTC().Format("2006-01-02_150405")+".json.gz")
	return path, atomicfile.Write(path, body, 0o600)
}

// ReadBackup reads a backup, gzipped or plain JSON.
func ReadBackup(r io.Reader) (store.Backup, error) {
	var b store.Backup
	br := bufio.NewReader(io.LimitReader(r, maxBackup+1))
	var src io.Reader = br
	if head, _ := br.Peek(2); len(head) == 2 && head[0] == 0x1f && head[1] == 0x8b {
		zr, err := gzip.NewReader(br)
		if err != nil {
			return b, err
		}
		defer zr.Close()
		src = io.LimitReader(zr, 4*maxBackup)
	}
	return decodeBackup(json.NewDecoder(src))
}

// decodeBackup reads a backup one piece at a time: each workspace, tree, link result, tab snapshot and tab note is
// decoded on its own, so only that piece's raw JSON is held at once, never the whole file (which Decode on the
// document would buffer before parsing). Unknown keys are skipped, as Decode would; a null list or map is empty.
func decodeBackup(dec *json.Decoder) (store.Backup, error) {
	var b store.Backup
	if err := expectDelim(dec, '{'); err != nil {
		return b, err
	}
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return b, err
		}
		key, _ := t.(string)
		switch key {
		case "format":
			err = dec.Decode(&b.Format)
		case "version":
			err = dec.Decode(&b.Version)
		case "created":
			err = dec.Decode(&b.Created)
		case "prefs":
			err = dec.Decode(&b.Prefs)
		case "workspaces":
			err = eachInList(dec, func() error {
				var w store.BackupWorkspace
				if err := dec.Decode(&w); err != nil {
					return err
				}
				b.Workspaces = append(b.Workspaces, w)
				return nil
			})
		case "tabs":
			err = eachInList(dec, func() error {
				var x store.TabSnapshot
				if err := dec.Decode(&x); err != nil {
					return err
				}
				b.Tabs = append(b.Tabs, x)
				return nil
			})
		case "tab_notes":
			err = eachInList(dec, func() error {
				var x store.TabNote
				if err := dec.Decode(&x); err != nil {
					return err
				}
				b.TabNotes = append(b.TabNotes, x)
				return nil
			})
		case "trees":
			b.Trees = map[string]store.Tree{}
			err = eachInMap(dec, func(k string) error {
				var x store.Tree
				if err := dec.Decode(&x); err != nil {
					return err
				}
				b.Trees[k] = x
				return nil
			})
		case "links":
			b.Links = map[string]store.LinkResult{}
			err = eachInMap(dec, func(k string) error {
				var x store.LinkResult
				if err := dec.Decode(&x); err != nil {
					return err
				}
				b.Links[k] = x
				return nil
			})
		default:
			var skip json.RawMessage
			err = dec.Decode(&skip)
		}
		if err != nil {
			return b, fmt.Errorf("%s: %w", key, err)
		}
	}
	return b, expectDelim(dec, '}')
}

func expectDelim(dec *json.Decoder, want json.Delim) error {
	t, err := dec.Token()
	if err != nil {
		return err
	}
	if d, ok := t.(json.Delim); !ok || d != want {
		return fmt.Errorf("expected %q, found %v", want, t)
	}
	return nil
}

// eachInList calls one for each element of a JSON array (nothing for null), with the decoder at that element.
func eachInList(dec *json.Decoder, one func() error) error {
	t, err := dec.Token()
	if err != nil || t == nil {
		return err
	}
	if d, ok := t.(json.Delim); !ok || d != '[' {
		return fmt.Errorf("expected a list, found %v", t)
	}
	for dec.More() {
		if err := one(); err != nil {
			return err
		}
	}
	return expectDelim(dec, ']')
}

// eachInMap calls one for each key of a JSON object (nothing for null), with the decoder at that key's value.
func eachInMap(dec *json.Decoder, one func(key string) error) error {
	t, err := dec.Token()
	if err != nil || t == nil {
		return err
	}
	if d, ok := t.(json.Delim); !ok || d != '{' {
		return fmt.Errorf("expected an object, found %v", t)
	}
	for dec.More() {
		k, err := dec.Token()
		if err != nil {
			return err
		}
		key, _ := k.(string)
		if err := one(key); err != nil {
			return err
		}
	}
	return expectDelim(dec, '}')
}

// restore adds what a backup holds and replaces nothing (store.Restore).
func (s *Server) restore(w http.ResponseWriter, r *http.Request) {
	b, err := ReadBackup(http.MaxBytesReader(w, r.Body, maxBackup))
	if err != nil {
		writeErr(w, 400, "not a readable backup: "+err.Error())
		return
	}
	// Not cut short when the browser disconnects: a restore runs to its end, or rolls itself back.
	ctx := context.WithoutCancel(r.Context())
	saved, err := s.backupFirst(ctx)
	if err != nil {
		writeErr(w, 500, "could not back up first, so nothing was restored: "+err.Error())
		return
	}
	res, err := store.Restore(ctx, s.Data, b, s.Now())
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	_, _ = s.Bus.Publish("backup.restored", map[string]any{"workspaces": res.Workspaces, "entries": res.Entries, "links": res.Links, "backup": saved})
	writeJSON(w, 200, struct {
		store.Restored
		Backup string `json:"backup,omitempty"` // where everything was saved first
	}{res, saved})
}

// settings shows the configuration in force, without secrets. It is read-only on purpose: a token that could change
// the server's mode or address could open it to the network. Change settings in the config files and restart.
func (s *Server) settings(w http.ResponseWriter, _ *http.Request) {
	c := s.Cfg
	writeJSON(w, 200, map[string]any{
		"server":        map[string]any{"addr": c.Server.Addr, "mode": c.Server.Mode},
		"storage":       map[string]any{"driver": c.Storage.Driver, "path": c.Storage.Path},
		"webhooks":      map[string]any{"timeout": c.Webhooks.Timeout.String(), "attempts": c.Webhooks.Attempts},
		"auth":          map[string]any{"session_ttl": c.Auth.SessionTTL.String()},
		"api_token_set": c.APIToken != "",
		"note":          "Read-only. Change these in ~/.config/browser-foreman (config.json, .env) or BROFO_* variables, then restart the server.",
	})
}
