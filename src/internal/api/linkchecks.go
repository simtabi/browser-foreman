package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/simtabi/browser-foreman/src/internal/linkcheck"
	"github.com/simtabi/browser-foreman/src/internal/store"
)

// checkRunner holds the one link check that may run at a time, and the finished ones until the server restarts.
type checkRunner struct {
	mu    sync.Mutex
	jobs  map[string]*linkcheck.Job
	order []string            // job ids, oldest first
	stats map[string]*statBox // per job: what changed
	live  string              // the running job's id, "" when none
	after sync.WaitGroup      // each job's goroutine: its wait, report and follow-up lookups
}

// WaitChecks waits until every link check's goroutine has ended, follow-up lookups included, so nothing writes to
// the store afterwards. Tests, here and in mcpserver, call it before their folders are removed.
func (s *Server) WaitChecks() { s.checks.after.Wait() }

// statBox holds one check's counts with the lock its callbacks hold while counting, so a reader takes a copy under
// the same lock instead of reading them as they change.
type statBox struct {
	mu sync.Mutex
	v  runStat
	// previous is, for each link whose status this run changed, what it was before ("" for a link never checked), so
	// a report can tell a link that just broke from one that was dead already.
	previous map[string]string
}

func (b *statBox) snapshot() runStat {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.v
}

func (b *statBox) changed() map[string]string {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make(map[string]string, len(b.previous))
	for k, v := range b.previous {
		out[k] = v
	}
	return out
}

// keptChecks is how many finished checks listChecks still reports; older ones are forgotten.
const keptChecks = 50

// runStat counts, for one check, the links that broke and the ones that came back.
type runStat struct {
	Workspace   string `json:"workspace"`
	NewlyBroken int    `json:"newly_broken"`
	Fixed       int    `json:"fixed"`
	// NewlyConfirmed counts links this check confirmed dead (a second dead result at least a day after the first):
	// what the scheduled re-check's notification reports as stopped working.
	NewlyConfirmed int `json:"newly_confirmed"`
	// SaveErrors counts results that could not be saved: the check ran, but those links keep what was known before.
	SaveErrors int `json:"save_errors,omitempty"`
}

// webURLs lists the http and https addresses of the bookmarks under the given nodes (every bookmark when none).
func webURLs(t store.Tree, nodes []string) []string {
	want := map[string]bool{}
	for _, n := range nodes {
		want[n] = true
	}
	var out []string
	var walk func(n *store.Node, in bool)
	walk = func(n *store.Node, in bool) {
		for _, c := range n.Children {
			hit := in || len(want) == 0 || want[c.ID]
			if c.Kind == store.KindFolder {
				walk(c, hit)
			} else if hit && (strings.HasPrefix(c.URL, "https://") || strings.HasPrefix(c.URL, "http://")) {
				out = append(out, c.URL)
			}
		}
	}
	walk(t.Root, false)
	return out
}

// startCheck checks a workspace's links (or those under `nodes`) in the background. One check runs at a time.
func (s *Server) startCheck(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Workspace string   `json:"workspace"`
		Nodes     []string `json:"nodes"`
	}
	if !decode(w, r, &in) {
		return
	}
	x, err := s.Data.Workspace(r.Context(), in.Workspace)
	if errors.Is(err, store.ErrNotFound) {
		writeErr(w, 404, "no workspace with that id")
		return
	} else if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	t, err := s.head(r, x)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	urls := webURLs(t, in.Nodes)
	if len(urls) == 0 {
		writeErr(w, 400, "no web links to check there")
		return
	}
	job, err := s.StartCheck(x.ID, urls)
	if errors.Is(err, errCheckRunning) {
		writeErr(w, 409, err.Error())
		return
	}
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 202, map[string]any{"job": job.View()})
}

func (s *Server) job(w http.ResponseWriter, r *http.Request) (*linkcheck.Job, bool) {
	s.checks.mu.Lock()
	j := s.checks.jobs[r.PathValue("id")]
	s.checks.mu.Unlock()
	if j == nil {
		writeErr(w, 404, "no link check with that id (finished checks are forgotten when the server restarts)")
		return nil, false
	}
	return j, true
}

// getCheck reports progress; ?results=1 adds every result so far, by URL, and with &from=N only those after the first
// N, with "next" to ask from next time.
func (s *Server) getCheck(w http.ResponseWriter, r *http.Request) {
	j, ok := s.job(w, r)
	if !ok {
		return
	}
	out := map[string]any{"job": j.View()}
	if r.URL.Query().Get("results") == "1" {
		if from := r.URL.Query().Get("from"); from != "" {
			n, err := strconv.Atoi(from)
			if err != nil || n < 0 {
				writeErr(w, 400, "from must be a count of results already read")
				return
			}
			out["results"], out["next"] = j.ResultsFrom(n)
		} else {
			out["results"] = j.Results()
		}
		s.checks.mu.Lock()
		box := s.checks.stats[j.ID]
		s.checks.mu.Unlock()
		if box != nil {
			out["previous"] = box.changed() // url → status before this run, for the links it changed
		}
	}
	writeJSON(w, 200, out)
}

func (s *Server) controlCheck(verb string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		j, ok := s.job(w, r)
		if !ok {
			return
		}
		did := map[string]func() bool{"pause": j.Pause, "resume": j.Resume, "cancel": j.Cancel}[verb]()
		if !did {
			writeErr(w, 409, "the check is "+j.View().State)
			return
		}
		writeJSON(w, 200, map[string]any{"job": j.View()})
	}
}

// getLinks returns what the last checks found for a workspace's links, by URL.
func (s *Server) getLinks(w http.ResponseWriter, r *http.Request) {
	x, ok := s.workspace(w, r)
	if !ok {
		return
	}
	t, err := s.head(r, x)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	links, err := s.Data.Links(r.Context(), webURLs(t, nil))
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"links": links})
}

var errCheckRunning = errors.New("a link check is already running")

// StartCheck checks urls (a workspace's) in the background; one check runs at a time (errCheckRunning).
func (s *Server) StartCheck(wsID string, urls []string) (*linkcheck.Job, error) {
	s.checks.mu.Lock()
	defer s.checks.mu.Unlock()
	if s.checks.jobs == nil {
		s.checks.jobs, s.checks.stats = map[string]*linkcheck.Job{}, map[string]*statBox{}
	}
	if s.checks.live != "" {
		return nil, fmt.Errorf("%w: %s", errCheckRunning, s.checks.live)
	}
	prev, err := s.Data.Links(context.Background(), urls)
	if err != nil {
		return nil, err
	}
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	id := "lc_" + hex.EncodeToString(b)
	box := &statBox{v: runStat{Workspace: wsID}}
	mu, stat := &box.mu, &box.v // the callbacks count under box.mu, which readers take too
	var batch, archive []store.LinkResult
	var failing []string
	changed, dead := 0, 0
	flush := func() {
		mu.Lock()
		todo := batch
		batch = nil
		mu.Unlock()
		if len(todo) > 0 {
			if err := s.Data.SaveLinks(context.Background(), todo); err != nil {
				mu.Lock()
				stat.SaveErrors += len(todo)
				mu.Unlock()
				s.say("Link check results not saved: %v", err)
			}
		}
	}
	job := s.Checker.Start(id, urls, 12, func(res linkcheck.Result) linkcheck.Result {
		before, known := prev[res.URL]
		mu.Lock()
		if known && res.Status == linkcheck.StatusDead && before.Status != linkcheck.StatusDead {
			stat.NewlyBroken++
		}
		if known && before.Status == linkcheck.StatusDead && res.Status == linkcheck.StatusOK {
			stat.Fixed++
		}
		mu.Unlock()
		// A check that could not reach the site says nothing new about it: keep what an earlier check found, so a
		// network hiccup never turns a working or dead link into "could not verify".
		// It is still an attempt: save what was known with this check's time, or the link stays due and the hourly
		// sweep comes back to this workspace for ever, never reaching the ones after it.
		if res.Status == linkcheck.StatusUnverified && known && before.Status != linkcheck.StatusUnverified {
			kept := before
			kept.Checked = res.Checked
			mu.Lock()
			batch = append(batch, kept)
			mu.Unlock()
			return res
		}
		res = linkcheck.Settle(before, known, res)
		mu.Lock()
		if res.Confirmed && !(known && before.Confirmed) {
			stat.NewlyConfirmed++
		}
		if res.Confirmed && res.Archive == "" {
			archive = append(archive, res)
		}
		if res.Status == linkcheck.StatusDead || res.Status == linkcheck.StatusUnverified {
			failing = append(failing, res.URL)
		}
		batch = append(batch, res)
		full := len(batch) >= 50
		if res.Status == linkcheck.StatusDead {
			dead++
		}
		if !known || before.Status != res.Status {
			changed++
			if box.previous == nil {
				box.previous = map[string]string{}
			}
			box.previous[res.URL] = before.Status // under mu, which is box.mu
		}
		mu.Unlock()
		if known && before.Status != res.Status {
			_, _ = s.Bus.Publish("link.checked", map[string]any{"url": res.URL, "status": res.Status, "previous": before.Status, "final": res.Final, "note": res.Note})
		}
		if full {
			flush()
		}
		return res
	})
	s.checks.jobs[id], s.checks.live = job, id
	s.checks.stats[id] = box
	s.checks.order = append(s.checks.order, id)
	s.forgetOldChecks()
	_, _ = s.Bus.Publish("linkcheck.started", map[string]any{"id": id, "workspace": wsID, "total": job.Total})
	s.checks.after.Add(1)
	go func() {
		defer s.checks.after.Done()
		job.Wait()
		flush()
		v := job.View()
		s.checks.mu.Lock()
		s.checks.live = ""
		s.checks.mu.Unlock()
		mu.Lock()
		_, _ = s.Bus.Publish("linkcheck.finished", map[string]any{"id": id, "workspace": wsID, "state": v.State, "checked": v.Checked, "total": v.Total, "changed": changed, "dead": dead, "save_errors": stat.SaveErrors})
		found, fails := archive, failing
		mu.Unlock()
		if v.State == linkcheck.Done { // after the run is reported finished: these are slow and optional
			s.askGitHub(fails)
			s.askStackExchange(fails)
			s.renderBlocked(fails)
			s.lookUpArchives(found)
		}
	}()
	return job, nil
}

// forgetOldChecks keeps the newest keptChecks checks (and the running one); s.checks.mu is held.
func (s *Server) forgetOldChecks() {
	for len(s.checks.order) > keptChecks {
		id := s.checks.order[0]
		if id == s.checks.live {
			break
		}
		delete(s.checks.jobs, id)
		delete(s.checks.stats, id)
		s.checks.order = s.checks.order[1:]
	}
}

// say tells the console (serve's terminal or the service log) about a problem worth seeing; quiet in tests.
func (s *Server) say(format string, a ...any) {
	if s.Console != nil {
		fmt.Fprintf(s.Console, format+"\n", a...)
	}
}

// saveResults saves results from the optional steps after a check, reporting a failure instead of dropping it.
func (s *Server) saveResults(ctx context.Context, rs []store.LinkResult) {
	if err := s.Data.SaveLinks(ctx, rs); err != nil {
		s.say("Link check results not saved: %v", err)
	}
}

// listChecks reports the running check and the earlier ones since the server started, newest first.
func (s *Server) listChecks(w http.ResponseWriter, _ *http.Request) {
	s.checks.mu.Lock()
	defer s.checks.mu.Unlock()
	type run struct {
		linkcheck.View
		runStat
	}
	out := []run{}
	for i := len(s.checks.order) - 1; i >= 0; i-- {
		id := s.checks.order[i]
		out = append(out, run{s.checks.jobs[id].View(), s.checks.stats[id].snapshot()})
	}
	var live any
	if s.checks.live != "" {
		live = s.checks.live
	}
	writeJSON(w, 200, map[string]any{"running": live, "runs": out})
}

// maxArchiveLookups caps the Internet Archive questions one run asks, so a first run over a large, long-neglected
// library does not send thousands of addresses at once; the rest are asked on later runs.
const maxArchiveLookups = 200

// lookUpArchives asks the Internet Archive for a copy of each confirmed-dead link, one at a time, when the owner turned
// that on (Prefs.Wayback): it sends the addresses to archive.org. Found copies are saved with the link.
func (s *Server) lookUpArchives(rs []store.LinkResult) {
	ctx := context.Background()
	p, err := store.LoadPrefs(ctx, s.Data)
	if err != nil || !p.Wayback || len(rs) == 0 {
		return
	}
	end := s.WaybackAPI
	if end == "" {
		end = linkcheck.WaybackAPI
	}
	// Only links still confirmed dead now: GitHub's API may have cleared some since the run.
	asked := make([]string, len(rs))
	for i, r := range rs {
		asked[i] = r.URL
	}
	now0, err := s.Data.Links(ctx, asked)
	if err != nil {
		return
	}
	rs = slices.DeleteFunc(slices.Clone(rs), func(r store.LinkResult) bool {
		c := now0[r.URL]
		return c.Status != linkcheck.StatusDead || !c.Confirmed || c.Archive != ""
	})
	copies := map[string]string{}
	var urls []string
	for _, r := range rs[:min(len(rs), maxArchiveLookups)] {
		if a := s.Checker.Wayback(ctx, end, r.URL); a != "" {
			copies[r.URL] = a
			urls = append(urls, r.URL)
		}
	}
	if len(urls) == 0 {
		return
	}
	// Lookups take a while: save each copy onto the link as it is now, and only if it is still dead.
	now, err := s.Data.Links(ctx, urls)
	if err != nil {
		return
	}
	var found []store.LinkResult
	for u, r := range now {
		if r.Status == linkcheck.StatusDead {
			r.Archive = copies[u]
			found = append(found, r)
		}
	}
	s.saveResults(ctx, found)
}

// maxGitHubLookups caps the GitHub questions one run asks (each takes a few API calls).
const maxGitHubLookups = 500

// askGitHub settles failing github.com and gist.github.com links through GitHub's API (linkcheck.GitHub), which
// tells a deleted repository from a private or renamed one. It stops when the API budget is spent; what it learns is
// folded into each link as any check is (linkcheck.Settle).
func (s *Server) askGitHub(urls []string) {
	if s.GitHub == nil || len(urls) == 0 {
		return
	}
	ctx := context.Background()
	asked := 0
	for _, u := range urls {
		if asked == maxGitHubLookups {
			return
		}
		r, ok, limited := linkcheck.GitHub(ctx, s.GitHub, u)
		if !ok {
			continue
		}
		asked++
		if limited {
			return // the budget is spent: the rest keep what the run found
		}
		r.URL, r.Checked = u, s.Checker.Now().UTC()
		prev, err := s.Data.Links(ctx, []string{u})
		if err != nil {
			return
		}
		before, known := prev[u]
		s.saveResults(ctx, []store.LinkResult{linkcheck.Settle(before, known, r)})
	}
}

// maxRenders caps the pages one run opens in Chrome (each takes some seconds), and renderAtOnce how many at a time.
const (
	maxRenders   = 300
	renderAtOnce = 2
)

// renderBlocked opens the run's links that are still unverified (after GitHub's API had its say) in headless Chrome,
// as the owner would, and settles them from what Chrome shows (linkcheck.FromRender): a bot check that a browser
// passes, a 403 to scripts only. Prefs.RenderChecks turns it off; without a Chromium browser it does nothing.
func (s *Server) renderBlocked(urls []string) {
	ctx := context.Background()
	p, err := store.LoadPrefs(ctx, s.Data)
	if err != nil || !p.RenderChecks || len(urls) == 0 {
		return
	}
	sn := s.snapper()
	if sn.Chrome == "" {
		return
	}
	now, err := s.Data.Links(ctx, urls)
	if err != nil {
		return
	}
	var todo []string
	for _, u := range urls {
		if now[u].Status == linkcheck.StatusUnverified && len(todo) < maxRenders {
			todo = append(todo, u)
		}
	}
	queue := make(chan string)
	var wg sync.WaitGroup
	for range renderAtOnce {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for u := range queue {
				dom, err := sn.Render(ctx, u)
				if err != nil {
					continue
				}
				r, ok := linkcheck.FromRender(dom, u)
				if !ok {
					continue
				}
				r.URL, r.Checked = u, s.Checker.Now().UTC()
				prev, err := s.Data.Links(ctx, []string{u})
				if err != nil || prev[u].Status != linkcheck.StatusUnverified {
					continue // settled meanwhile
				}
				s.saveResults(ctx, []store.LinkResult{linkcheck.Settle(prev[u], true, r)})
			}
		}()
	}
	for _, u := range todo {
		queue <- u
	}
	close(queue)
	wg.Wait()
}

// askStackExchange settles failing Stack Exchange question links (Stack Overflow and its sister sites, which answer
// scripts with 403) through the public API, a hundred to a request; what it learns is folded in as any check is.
func (s *Server) askStackExchange(urls []string) {
	if len(urls) == 0 {
		return
	}
	ctx := context.Background()
	end := s.StackExchangeAPI
	if end == "" {
		end = linkcheck.StackExchangeAPI
	}
	found := s.Checker.StackExchange(ctx, end, urls)
	if len(found) == 0 {
		return
	}
	keys := make([]string, 0, len(found))
	for u := range found {
		keys = append(keys, u)
	}
	prev, err := s.Data.Links(ctx, keys)
	if err != nil {
		return
	}
	now := s.Checker.Now().UTC()
	var save []store.LinkResult
	for u, r := range found {
		r.URL, r.Checked = u, now
		before, known := prev[u]
		save = append(save, linkcheck.Settle(before, known, r))
	}
	s.saveResults(ctx, save)
}
