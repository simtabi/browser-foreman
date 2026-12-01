// The counts shown above a workspace's history: how many changes it keeps, which one is now, and how many of them are
// undos, redos and go-backs.

export interface Step { seq: number; op: string }

export function progress(all: Step[], head: number): string {
  const n = (op: string) => all.filter(e => e.op === op).length;
  const parts = [`${all.length} ${all.length === 1 ? "change" : "changes"} kept`, `now at #${head}`];
  for (const [op, word] of [["undo", "undone"], ["redo", "redone"], ["rollback", "went back"]] as const) {
    if (n(op)) parts.push(`${n(op)} ${word}`);
  }
  return parts.join(" · ");
}
