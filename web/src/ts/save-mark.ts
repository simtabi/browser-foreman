// A save the page sends as it closes (a keepalive PUT) can land after the reload that follows it has already been
// rendered from the old tree. The page marks each save it sends and clears the mark when the answer comes; a mark
// still there on the next load means that load may predate the save. Storage that refuses is treated as no mark.

interface Store { getItem(k: string): string | null; setItem(k: string, v: string): void; removeItem(k: string): void }

const key = (workspace: string): string => `bf-save-sent:${workspace}`;

/** A save against head is on its way. */
export function markSending(s: Store, workspace: string, head: number): void {
  try { s.setItem(key(workspace), String(head)); } catch { /* storage refused: the page works without the check */ }
}

/** The save was answered. */
export function markDone(s: Store, workspace: string): void {
  try { s.removeItem(key(workspace)); } catch { /* nothing to clear */ }
}

/** The head this load should wait to see passed (the page was rendered at or before it), or null. The mark is read
 *  once and removed, so a save that failed can hold up only the one load after it. */
export function waitPast(s: Store, workspace: string, renderedHead: number): number | null {
  let v: string | null;
  try { v = s.getItem(key(workspace)); s.removeItem(key(workspace)); } catch { return null; }
  const sent = v === null ? NaN : Number(v);
  return Number.isFinite(sent) && renderedHead <= sent ? sent : null;
}
