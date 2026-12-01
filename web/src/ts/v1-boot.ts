// Runs before the page script when the Go server serves the page (it sets window.BF_V1). It turns the server's tree
// into the page's data (window.BF_PAGE, read by the page as DATA) and installs window.BM_WS, the workspace hooks the
// page already uses: the page's saves become PUT /api/v1/workspaces/{id}/tree, undo and redo go to the server.

import { type Media, toPage, fromPage, linkFields, type V1Tree, type V1Link, type PageState } from "./v1";
import { treePatch } from "./tree-delta";
import { legacy } from "./v1-compat";
import { watchRequests } from "./busy";
import { markDone, markSending, waitPast } from "./save-mark";
import { decide, drop, held, hold, keep, pending, release } from "./unsent";

export interface WorkspaceInfo { id: string; name: string; head: number; notes?: string; locked?: boolean; archived?: boolean; color?: string; icon?: string }
interface Boot {
  workspace: WorkspaceInfo;
  workspaces: WorkspaceInfo[];
  tree: V1Tree;
  built: string;
  can: { undo: string | null; redo: string | null };
  auth: { token?: string; csrf?: string };
  links: Record<string, V1Link>;
  media?: Media;
}
interface CheckView { id: string; state: string; total: number; checked: number; started: string; done: boolean }

declare global { interface Window { BF_V1?: Boot; BF_PAGE?: unknown; BM_WS?: unknown } }

const boot = window.BF_V1;
if (boot) {
  watchRequests();  // saves show a spinner in the button that started them, which stays off until the answer
  const page = toPage(boot.tree, boot.built, boot.links ?? {}, boot.media);
  window.BF_PAGE = page.data;
  let state: PageState = page.state, urls: Record<string, string> = {}, head = boot.workspace.head;
  const base = `api/v1/workspaces/${encodeURIComponent(boot.workspace.id)}`;
  const headers = (): Record<string, string> => {
    const h: Record<string, string> = { "Content-Type": "application/json" };
    if (boot.auth.token) h.Authorization = `Bearer ${boot.auth.token}`;
    if (boot.auth.csrf) h["X-CSRF-Token"] = boot.auth.csrf;
    return h;
  };
  // This is the workspace in use now: background tab snapshots are saved into its pool (its own, or the shared one).
  // A viewer may not change that, and the page works the same either way.
  void fetch(`${base}/open`, { method: "POST", headers: headers() }).catch(() => undefined);
  const newId = (): string => "f" + Array.from(crypto.getRandomValues(new Uint8Array(6)), b => b.toString(16).padStart(2, "0")).join("");

  // A save the server refused stays on screen until it is dealt with: a Tabler alert with what happened and what to
  // do, never a toast that times out over an unsaved edit.
  type Act = { label: string; run: () => void; primary?: boolean };
  // A banner about an edit kept from an earlier page has its own id, so the page's next save does not clear it.
  const banner = (title: string, text: string, kind: "danger" | "warning", acts: Act[] = [], id = "bfSaveBanner"): void => {
    document.getElementById(id)?.remove();
    const el = document.createElement("div");
    el.id = id; el.setAttribute("role", "alert");
    el.className = `alert alert-${kind} alert-dismissible bg-surface shadow-lg mb-0 bf-save-banner`;
    const row = document.createElement("div"); row.className = "d-flex gap-3";
    const ic = document.createElement("i"); ic.className = `ti ${kind === "danger" ? "ti-alert-circle" : "ti-alert-triangle"} alert-icon fs-2`;
    const box = document.createElement("div"); box.className = "min-w-0";
    const h = document.createElement("h4"); h.className = "alert-title"; h.textContent = title;
    const d = document.createElement("div"); d.className = "text-secondary"; d.textContent = text;
    box.append(h, d);
    if (acts.length) {
      const list = document.createElement("div"); list.className = "btn-list mt-3";
      for (const a of acts) {
        const b = document.createElement("button"); b.type = "button";
        b.className = `btn btn-sm ${a.primary ? `btn-${kind}` : ""}`; b.textContent = a.label; b.onclick = a.run;
        list.append(b);
      }
      box.append(list);
    }
    const x = document.createElement("button"); x.type = "button"; x.className = "btn-close"; x.setAttribute("aria-label", "Close"); x.onclick = () => el.remove();
    row.append(ic, box); el.append(row, x);
    document.body.append(el);
  };
  // Keep my change: the other change stays in the history (undo or History bring it back); this edit goes on top.
  const keepMine = async (): Promise<void> => {
    try {
      const r = await fetch(base, { headers: headers() });
      const j = await r.json() as { workspace?: { head: number } };
      if (!r.ok || !j.workspace) throw new Error(`the server answered ${r.status}`);
      head = j.workspace.head; document.getElementById("bfSaveBanner")?.remove(); flush();
    } catch (e) { banner("Not saved", String(e), "danger"); }
  };

  let timer: ReturnType<typeof setTimeout> | undefined, sending: Promise<void> | null = null, dirty = false, lastSent = "";
  const id = boot.workspace.id;
  // The tree the server holds at a head, as this page would send it: a save made on that head sends only what changed
  // (tree-delta.ts, PATCH), and a page left as it loaded sends nothing at all.
  let saved: { tree: V1Tree; head: number } = { tree: fromPage(state, urls, page, newId), head };
  const loaded = JSON.stringify(saved.tree);
  // What the save button area says: the page writes "Edited" as soon as an edit is made; this follows the save itself.
  const status = (text: string): void => { const e = document.getElementById("edited"); if (e) e.textContent = text; };
  const send = async (): Promise<void> => {
    dirty = false;
    const full = fromPage(state, urls, page, newId), body = JSON.stringify(full);
    if (body === (lastSent || loaded)) return; // nothing changed since the last save, or since the page loaded
    keep(localStorage, id, head, body); // the edit survives the page closing before the server confirms it (unsent.ts)
    markSending(sessionStorage, id, head); // cleared below once answered; left behind if the page closes first
    status("Saving…");
    const put = (): Promise<Response> => fetch(`${base}/tree`, { method: "PUT", headers: { ...headers(), "If-Match": `"${head}"` }, body, keepalive: body.length < 60_000 });
    let r: Response;
    const patch = saved.head === head ? JSON.stringify(treePatch(saved.tree, full)) : "";
    if (patch && patch.length < body.length) {
      r = await fetch(`${base}/tree`, { method: "PATCH", headers: { ...headers(), "If-Match": `"${head}"` }, body: patch, keepalive: patch.length < 60_000 });
      if (r.status === 422) r = await put(); // the patch did not fit what the server holds: send the whole tree
    } else r = await put();
    markDone(sessionStorage, id);
    if (r.status === 412) return status("Not saved: changed somewhere else"), banner("Changed somewhere else", "Another window, the extension or the API changed these bookmarks after this page loaded, so your last edit was not saved yet.", "warning",
      [{ label: "Reload", run: () => location.reload(), primary: true }, { label: "Keep my change", run: () => void keepMine() }]);
    const j = await r.json().catch(() => ({})) as { error?: string; entry?: { seq: number; summary: string } | null };
    if (!r.ok) return status("Not saved"), banner("Not saved", j.error ?? `The server answered ${r.status}.`, "danger", [{ label: "Try again", run: () => flush(), primary: true }]);
    lastSent = body;
    drop(localStorage, id, body);
    if (j.entry) { head = j.entry.seq; ws.can = { undo: j.entry.summary, redo: null }; }
    saved = { tree: full, head };
    // An item trashed on this page has no time in page.trashed yet, so fromPage would stamp it with "now" again on
    // every later build, and leaving the page would then send a save that changes nothing. Keep the time just sent.
    for (const t of full.trash ?? []) page.trashed[t.node.id] ??= t.reason ? { at: t.at, reason: t.reason } : { at: t.at };
    if (!sending || !dirty) status(`Saved · change #${head}`);
    document.getElementById("bfSaveBanner")?.remove();
  };
  // Keep what the page shows now, without sending it: for a page going away while a save is still on its way, whose
  // own answer will never come.
  const keepNow = (): void => {
    const body = JSON.stringify(fromPage(state, urls, page, newId));
    if (body !== lastSent) keep(localStorage, id, head, body);
  };
  const flush = (): void => {
    clearTimeout(timer);
    if (sending) { dirty = true; if (document.visibilityState === "hidden") keepNow(); return; }
    sending = send().catch(e => banner("Not saved", `${unreachable(e).message} Your edit is still on this page.`, "danger", [{ label: "Try again", run: () => flush(), primary: true }])).finally(() => { sending = null; if (dirty) flush(); });
  };
  // A page being hidden or closed sends at once: a timer does not fire during unload, so an edit made just before
  // closing used to be lost.
  const schedule = (): void => { clearTimeout(timer); if (document.visibilityState === "hidden") { flush(); return; } timer = setTimeout(flush, 400); };
  document.addEventListener("visibilitychange", () => { if (document.visibilityState === "hidden" && (timer || sending)) { keepNow(); flush(); } });
  addEventListener("pagehide", () => { if (timer || sending) { keepNow(); flush(); } });
  // The last page closed with a save still on its way, and this one was rendered before it landed: once the
  // workspace's head moves past it (within 3 seconds), load again to show the saved tree, unless an edit was made on
  // this page meanwhile (its own save then carries it, and a reload would drop what is still on its timer).
  // An edit an earlier page kept because the server never confirmed it (unsent.ts): send it again when nothing has
  // changed the workspace since, otherwise say it is there and let the owner restore or discard it.
  const resume = (): void => {
    const u = pending(localStorage, id);
    const d = decide(u, head, JSON.stringify(fromPage(state, urls, page, newId)));
    if (!u || d === "none") { drop(localStorage, id); return ask(); }
    const put = async (on: number): Promise<void> => {
      const r = await fetch(`${base}/tree`, { method: "PUT", headers: { ...headers(), "If-Match": `"${on}"` }, body: u.body });
      if (!r.ok) {
        const j = await r.json().catch(() => ({})) as { error?: string };
        throw new Error(j.error ?? `the server answered ${r.status}`);
      }
      drop(localStorage, id, u.body); location.reload();
    };
    const when = new Date(u.at).toLocaleString();
    if (d === "resend") {
      status("Saving the edit made before the page closed…");
      void put(head).catch(() => { hold(localStorage, id); ask(); }); // could not send it now: ask, as for a moved workspace
      return;
    }
    hold(localStorage, id);
    ask();
  };
  // An edit held for the owner's answer (unsent.ts hold): restore it on top of the workspace as it is now, or discard it.
  // Shown on every load until answered.
  const ask = (): void => {
    const u = held(localStorage, id);
    if (!u) return;
    const close = (): void => document.getElementById("bfUnsentBanner")?.remove();
    banner("An earlier edit was not saved", `An edit made at ${new Date(u.at).toLocaleString()} did not reach the server before the page closed${u.base === head ? "" : ", and these bookmarks have changed since"}. Restore it on top (anything changed since stays in the History, where Undo brings it back), or discard it.`, "warning",
      [{ label: "Restore it", run: () => void (async () => {
        try {
          await settle(); // an edit made on this page meanwhile goes first; the restored one lands on top of it
          const r = await fetch(base, { headers: headers() });
          const j = await r.json() as { workspace?: { head: number } };
          if (!r.ok || !j.workspace) throw new Error(`the server answered ${r.status}`);
          const p = await fetch(`${base}/tree`, { method: "PUT", headers: { ...headers(), "If-Match": `"${j.workspace.head}"` }, body: u.body });
          if (!p.ok) {
            const e = await p.json().catch(() => ({})) as { error?: string };
            throw new Error(e.error ?? `the server answered ${p.status}`);
          }
          release(localStorage, id); location.reload();
        } catch (e) { banner("Not restored", unreachable(e).message, "danger"); }
      })(), primary: true },
      { label: "Discard it", run: () => { release(localStorage, id); close(); } }], "bfUnsentBanner");
  };
  const sentAt = waitPast(sessionStorage, id, boot.workspace.head);
  if (sentAt === null) resume();
  else void (async () => {
    for (let i = 0; i < 15; i++) {
      await new Promise(r => setTimeout(r, 200));
      const j = await fetch(base, { headers: headers() }).then(r => r.json()).catch(() => null) as { workspace?: { head: number } } | null;
      if (timer || sending || lastSent) return; // an edit made on this page since: its own save shows the tree
      if (j?.workspace && j.workspace.head > sentAt) return location.reload();
    }
    resume(); // the save the last page sent never landed: what it kept is the edit
  })();
  // The page holds an edit for its own short timer before handing it over (page.ts persist); it registers how to hand
  // it over at once, so an undo or a dialog right after an edit finds it here.
  let flushPage = (): void => {};
  /** Every edit made on this page has reached the server. */
  const settle = async (): Promise<void> => { flushPage(); if (timer) flush(); while (sending) await sending; };

  const step = (verb: "undo" | "redo") => async (): Promise<void> => {
    await settle(); // an edit still waiting on its timer is sent first, so undo takes back the newest change
    const r = await fetch(`${base}/${verb}`, { method: "POST", headers: headers() });
    if (r.ok) return location.reload();
    const j = await r.json().catch(() => ({})) as { error?: string };
    banner(verb === "undo" ? "Nothing undone" : "Nothing redone", j.error ?? `The server answered ${r.status}.`, "danger");
  };

  // A request that gets no answer at all (the server stopped, or moved to another address) says so in words: the
  // browser's own "Failed to fetch" names neither the server nor what to do.
  const unreachable = (e: unknown): Error => e instanceof TypeError
    ? Object.assign(new Error(`Browser Foreman is not answering at ${location.origin}: it has stopped, or now runs on another address. Start it (browser-foreman serve, or service install) and this page carries on.`), { status: 0, offline: true })
    : e as Error;
  const call = async <T>(method: string, path: string, body?: unknown): Promise<T> => {
    // A change to a workspace from a dialog lands on top of this page's own edits, never racing one still on its timer.
    if (method !== "GET" && path.startsWith("workspaces/")) await settle();
    const r = await fetch(`api/v1/${path}`, { method, headers: headers(), body: body === undefined ? undefined : JSON.stringify(body) }).catch(e => { throw unreachable(e); });
    const j = await r.json().catch(() => ({})) as T & { error?: string };
    if (!r.ok) throw new Error(j.error ?? `the server answered ${r.status}`);
    return j;
  };
  // The page's older calls (api/tabs, api/open, api/rechecks…) are answered through /api/v1 (v1-compat.ts).
  const nativeFetch = window.fetch.bind(window);
  const callStatus = async (method: string, path: string, body?: unknown): Promise<any> => {
    const r = await nativeFetch(`api/v1/${path}`, { method, headers: headers(), body: body === undefined ? undefined : JSON.stringify(body) }).catch(e => { throw unreachable(e); });
    const j = await r.json().catch(() => ({}));
    if (!r.ok) throw Object.assign(new Error(j.error ?? `the server answered ${r.status}`), { status: r.status });
    return j;
  };
  window.fetch = async (input: RequestInfo | URL, init?: RequestInit): Promise<Response> => {
    const url = typeof input === "string" ? input : input instanceof URL ? input.href : input.url;
    const rel = url.replace(location.origin + "/", "").replace(/^\.?\//, "");
    if (!rel.startsWith("api/") || rel.startsWith("api/v1/")) return nativeFetch(input, init);
    const [path, query = ""] = rel.slice(4).split("?");
    let body: unknown;
    try { body = typeof init?.body === "string" ? JSON.parse(init.body) : undefined; } catch { body = undefined; }
    try {
      const a = await legacy(init?.method ?? "GET", path ?? "", query, body, callStatus, boot.workspace.id);
      if (!a) return new Response(JSON.stringify({ error: "not available with this server" }), { status: 404, headers: { "Content-Type": "application/json" } });
      return new Response(JSON.stringify(a.body), { status: a.status, headers: { "Content-Type": "application/json" } });
    } catch (e) {
      const err = e as Error & { status?: number };
      return new Response(JSON.stringify({ error: err.message }), { status: err.status ?? 502, headers: { "Content-Type": "application/json" } });
    }
  };

  // Link checks, in the shape the page's activity panel reads (it was written for the Python server's jobs).
  const pageIdsByURL = new Map<string, number[]>();
  for (const i of page.data.keep) pageIdsByURL.set(i.u, [...(pageIdsByURL.get(i.u) ?? []), i.id]);
  // A refresh re-checks links and takes snapshots: of the chosen pages again, or (for very many, Refresh all) of those
  // with none yet, since each snapshot starts a browser. No Chrome installed: checking alone.
  type SnapView = { id: string; total: number; done: number; failed: number; skipped: number; kept?: number; state: string };
  const snapOf = new Map<string, { id: string; urls: string[] }>();
  const refresh = async (ids: number[]): Promise<{ job: string; total: number }> => {
    const nodes = ids.map(id => page.ids[id - 1]).filter((x): x is string => !!x);
    const { job } = await call<{ job: CheckView }>("POST", "linkchecks", { workspace: boot.workspace.id, nodes });
    try {
      const s = await call<{ job: SnapView }>("POST", "snapshots", { workspace: boot.workspace.id, nodes, force: nodes.length <= 300 });
      snapOf.set(job.id, { id: s.job.id, urls: ids.map(id => page.data.keep[id - 1]?.u ?? "").filter(Boolean) });
    } catch { /* no browser to take snapshots with, or snapshots already running */ }
    return { job: job.id, total: job.total };
  };
  const readSoFar = new Map<string, number>(); // check id -> results already read while it ran
  const thumbKey = async (u: string): Promise<string> =>
    Array.from(new Uint8Array(await crypto.subtle.digest("SHA-1", new TextEncoder().encode(u))), b => b.toString(16).padStart(2, "0")).join("").slice(0, 16);
  const job = async (id: string): Promise<Record<string, unknown>> => {
    let j: { job: CheckView; results?: Record<string, V1Link>; next?: number };
    // While it runs, only the results that arrived since the last poll; once done, all of them.
    const from = readSoFar.get(id) ?? 0;
    try { j = await call("GET", `linkchecks/${encodeURIComponent(id)}?results=1&from=${from}`); } catch { return { done: true, state: "lost", results: {}, rendered: 0 }; }
    let v = j.job;
    if (v.done) {
      j = await call("GET", `linkchecks/${encodeURIComponent(id)}?results=1`);
      v = j.job;
      readSoFar.delete(id);
    } else readSoFar.set(id, j.next ?? from);
    const results: Record<string, unknown> = {};
    for (const [url, l] of Object.entries(j.results ?? {})) for (const pid of pageIdsByURL.get(url) ?? []) results[pid] = linkFields(l);
    const base = { state: v.state === "done" ? "done" : v.state, checked: v.checked, total: v.total, started: Date.parse(v.started) / 1000, results };
    const snap = snapOf.get(id);
    if (!v.done || !snap) return { ...base, phase: "checking", done: v.done, rendered: 0, render_total: 0 };  // results so far apply now
    let sv: SnapView;
    try { sv = (await call<{ job: SnapView }>("GET", `snapshots/${encodeURIComponent(snap.id)}`)).job; } catch { return { ...base, phase: "rendering", done: true, rendered: 0, render_total: 0 }; }
    const rendered = sv.done + sv.failed + sv.skipped + (sv.kept ?? 0);
    if (sv.state === "running") return { ...base, phase: "rendering", done: false, rendered, render_total: sv.total };
    for (const u of snap.urls) {  // only beside a check result: a snapshot alone must not clear a page's status
      const pids = (pageIdsByURL.get(u) ?? []).filter(pid => results[pid]);
      if (!pids.length) continue;
      const h = await thumbKey(u);
      for (const pid of pids) results[pid] = { ...(results[pid] as object), h };
    }
    snapOf.delete(id);
    return { ...base, state: v.state === "done" && sv.state === "cancelled" ? "cancelled" : base.state, phase: "rendering", done: true, rendered: sv.done, render_total: sv.total };
  };
  const ctl = (id: string, verb: string): Promise<unknown> => {
    const snap = snapOf.get(id);
    if (verb === "cancel" && snap) void call("POST", `snapshots/${encodeURIComponent(snap.id)}/cancel`).catch(() => null);
    return call("POST", `linkchecks/${encodeURIComponent(id)}/${verb}`).catch(() => null);
  };

  const ws = {
    refresh, job, ctl,
    v1: true,
    call,
    headers,
    workspace: boot.workspace,
    workspaces: boot.workspaces ?? [],
    locked: !!boot.workspace.locked,
    id: boot.workspace.id,
    can: boot.can,
    // "refreshed" (link results the page kept itself) is claimed and ignored: the server keeps results by address and
    // sends them with the page, while the page's numbers for bookmarks change from one load to the next.
    owns: (k: string): boolean => k === "urls" || k === "refreshed" || k.startsWith("tree-"),
    get: (k: string): unknown => k === "urls" ? urls : k.startsWith("tree-") ? state : null,
    set: (k: string, v: unknown): void => {
      if (k === "refreshed") return;
      if (k === "urls") urls = (v as Record<string, string>) ?? {};
      else if (k.startsWith("tree-")) state = (v as PageState) ?? page.state;
      else return;
      schedule();
    },
    undo: step("undo"),
    redo: step("redo"),
    /** Resolves once every edit made on this page has reached the server: for a change sent another way (a dialog's
     *  own call), so it lands on top of them rather than racing them. */
    saved: settle,
    /** The page's own hand-over, run first by saved(), undo and redo. */
    onFlush: (f: () => void): void => { flushPage = f; },
  };
  window.BM_WS = ws;
}
