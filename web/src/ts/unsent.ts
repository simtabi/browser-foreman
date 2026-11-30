// An edit the server has not confirmed is also kept in this browser's localStorage until it has.
//
// Closing a tab can lose a save: a keepalive request may carry at most 64 KB, and every save sends the whole tree, so
// on any sizeable library the last save is an ordinary request the browser cancels as the page goes. An edit made
// while another save is still on its way is held for that one, which never answers once the page has closed. A copy
// kept here survives both: the next page for the workspace sends it, or asks, when it finds one.
// Storage that refuses (private mode, quota) is treated as no copy, so the page works the same without it.

interface Store { getItem(k: string): string | null; setItem(k: string, v: string): void; removeItem(k: string): void }

/** A save not yet confirmed: the tree as sent, and the head it was made on. */
export interface Unsent { base: number; body: string; at: number }

const key = (workspace: string): string => `bf-unsent:${workspace}`;

/** Keep the newest unconfirmed save for the workspace, replacing any older one. */
export function keep(s: Store, workspace: string, base: number, body: string, at: number = Date.now()): void {
  try { s.setItem(key(workspace), JSON.stringify({ base, body, at })); } catch { /* storage refused or full */ }
}

/** The server confirmed this body: forget it, unless a newer edit has been kept since. */
export function drop(s: Store, workspace: string, body?: string): void {
  try {
    if (body !== undefined) {
      const u = pending(s, workspace);
      if (u && u.body !== body) return;
    }
    s.removeItem(key(workspace));
  } catch { /* nothing to forget */ }
}

/** The unconfirmed save kept for the workspace, or null (none, unreadable, or storage refused). */
export function pending(s: Store, workspace: string): Unsent | null {
  let v: string | null;
  try { v = s.getItem(key(workspace)); } catch { return null; }
  if (!v) return null;
  try {
    const u = JSON.parse(v) as Partial<Unsent>;
    return typeof u.base === "number" && typeof u.body === "string" && typeof u.at === "number" ? u as Unsent : null;
  } catch { return null; }
}

// An edit the owner has to decide about (the workspace changed since it was made) is moved aside, out of the way of
// the page's own saves, which would otherwise replace it before the owner answered.
const heldKey = (workspace: string): string => `bf-unsent-held:${workspace}`;

/** Move the kept save aside to wait for the owner's answer, and return it; it replaces any older one held. */
export function hold(s: Store, workspace: string): Unsent | null {
  const u = pending(s, workspace);
  if (!u) return held(s, workspace);
  try { s.setItem(heldKey(workspace), JSON.stringify(u)); s.removeItem(key(workspace)); } catch { return u; }
  return u;
}

/** The edit waiting for the owner's answer, or null. */
export function held(s: Store, workspace: string): Unsent | null {
  let v: string | null;
  try { v = s.getItem(heldKey(workspace)); } catch { return null; }
  if (!v) return null;
  try {
    const u = JSON.parse(v) as Partial<Unsent>;
    return typeof u.base === "number" && typeof u.body === "string" && typeof u.at === "number" ? u as Unsent : null;
  } catch { return null; }
}

/** The owner restored or discarded the held edit. */
export function release(s: Store, workspace: string): void {
  try { s.removeItem(heldKey(workspace)); } catch { /* nothing held */ }
}

/** What a newly loaded page does with a kept save:
 *  "none"   nothing kept, or the page already shows it (the save landed after all): forget it;
 *  "resend" nothing changed the workspace since the edit was made: send it now;
 *  "ask"    the workspace changed since: show the edit is there and let the owner restore or discard it. */
export function decide(u: Unsent | null, head: number, shown: string): "none" | "resend" | "ask" {
  if (!u || u.body === shown) return "none";
  return u.base === head ? "resend" : "ask";
}
