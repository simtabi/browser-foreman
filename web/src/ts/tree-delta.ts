// What a save sends when the page knows the tree the server holds: only the nodes that changed since then, for
// PATCH /api/v1/workspaces/{id}/tree (api/tree_patch.go). A node is one record, its children named by id, so moving a
// bookmark changes two folders' records and nothing else. Pure: no DOM, no network.

import type { V1Node, V1Tree, V1Trashed } from "./v1";

/** One node as the patch carries it; children are ids. */
export interface TreeRecord { id: string; kind: "folder" | "bookmark"; title: string; url?: string; note?: string; added?: number; rating?: number; tags?: string[]; children?: string[] }
/** root: the root's id; nodes: the records added or changed; trash: present when the Trash changed; count: every node, root included. */
export interface TreePatch { root: string; nodes: TreeRecord[]; trash?: V1Trashed[]; count: number }

function record(n: V1Node): TreeRecord {
  const r: TreeRecord = { id: n.id, kind: n.kind, title: n.title };
  if (n.url) r.url = n.url;
  if (n.note) r.note = n.note;
  if (n.added) r.added = n.added;
  if (n.rating) r.rating = n.rating;
  if (n.tags?.length) r.tags = n.tags;
  if (n.kind === "folder") r.children = (n.children ?? []).map(c => c.id);
  return r;
}

/** Every node of the tree (the Trash left out) as a record, by id, in its canonical JSON for comparing. */
export function records(t: V1Tree): Map<string, { rec: TreeRecord; json: string }> {
  const out = new Map<string, { rec: TreeRecord; json: string }>();
  const walk = (n: V1Node): void => {
    const rec = record(n);
    out.set(n.id, { rec, json: JSON.stringify(rec) });
    for (const c of n.children ?? []) walk(c);
  };
  walk(t.root);
  return out;
}

/** The patch that takes the tree the server holds (saved) to next. */
export function treePatch(saved: V1Tree, next: V1Tree): TreePatch {
  const before = records(saved), after = records(next);
  const nodes: TreeRecord[] = [];
  for (const [id, x] of after) if (before.get(id)?.json !== x.json) nodes.push(x.rec);
  const p: TreePatch = { root: next.root.id, nodes, count: after.size };
  if (JSON.stringify(saved.trash ?? []) !== JSON.stringify(next.trash ?? [])) p.trash = next.trash ?? [];
  return p;
}
