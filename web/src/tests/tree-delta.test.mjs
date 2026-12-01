// What a save sends when the page knows the server's tree: only the changed nodes (src/ts/tree-delta.ts). Run: npm run test:web
import { build } from "esbuild";
import assert from "node:assert/strict";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const o = await build({ entryPoints: [join(here, "..", "ts", "tree-delta.ts")], bundle: true, format: "esm", write: false, platform: "neutral" });
const M = await import("data:text/javascript;base64," + Buffer.from(o.outputFiles[0].text).toString("base64"));

let n = 0;
const eq = (a, b, why) => { assert.deepEqual(a, b, why); n++; };
const bm = (id, title) => ({ id, kind: "bookmark", title, url: `https://${id}.example/` });
const tree = () => ({ root: { id: "root", kind: "folder", title: "", children: [
  { id: "bar", kind: "folder", title: "Bookmarks Bar", children: [bm("a", "A"), bm("b", "B")] },
  { id: "other", kind: "folder", title: "Other bookmarks", children: [] }] } });
const ids = p => p.nodes.map(r => r.id).sort();

eq(M.treePatch(tree(), tree()), { root: "root", nodes: [], count: 5 }, "nothing changed: nothing sent");
let t = tree(); t.root.children[0].children[0].title = "A2";
eq(ids(M.treePatch(tree(), t)), ["a"], "a rename sends that bookmark only");
t = tree(); t.root.children[1].children.push(t.root.children[0].children.shift());
eq(ids(M.treePatch(tree(), t)), ["bar", "other"], "a move sends the two folders, not the bookmark");
t = tree(); t.root.children[0].children.push(bm("c", "C"));
let p = M.treePatch(tree(), t);
eq([ids(p), p.count], [["bar", "c"], 6], "a new bookmark is its record and its folder's");
eq(p.nodes.find(r => r.id === "bar").children, ["a", "b", "c"], "a folder names its children in order");
t = tree(); t.trash = [{ node: bm("z", "Z"), from: "bar", index: 0, at: 1 }];
p = M.treePatch(tree(), t);
eq([p.nodes.length, p.trash?.length], [0, 1], "a changed Trash goes whole; the tree does not");

// The case this is for: one rename in 4,000 bookmarks.
const big = () => ({ root: { id: "root", kind: "folder", title: "", children: [{ id: "bar", kind: "folder", title: "Bar",
  children: Array.from({ length: 4000 }, (_, i) => bm("b" + i, "Bookmark " + i)) }] } });
const after = big(); after.root.children[0].children[7].title = "Renamed";
const sent = JSON.stringify(M.treePatch(big(), after)), whole = JSON.stringify(after);
eq(sent.length < 300 && whole.length > 200_000, true, `one rename sends ${sent.length} bytes, not ${whole.length}`);
console.log(`tree-delta: ${n} checks passed`);
