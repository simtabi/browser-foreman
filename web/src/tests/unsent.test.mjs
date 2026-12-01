// An edit kept until the server confirms it, so closing the tab cannot lose it (src/ts/unsent.ts). Run: npm run test:web
import { build } from "esbuild";
import assert from "node:assert/strict";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const o = await build({ entryPoints: [join(here, "..", "ts", "unsent.ts")], bundle: true, format: "esm", write: false, platform: "neutral" });
const M = await import("data:text/javascript;base64," + Buffer.from(o.outputFiles[0].text).toString("base64"));

const mem = () => { const m = new Map(); return { getItem: k => m.get(k) ?? null, setItem: (k, v) => m.set(k, String(v)), removeItem: k => m.delete(k) }; };
let n = 0;
const eq = (a, b, why) => { assert.deepEqual(a, b, why); n++; };

// A tree far past the 64 KB a keepalive request may carry: the case this exists for.
const big = JSON.stringify({ root: Array.from({ length: 5000 }, (_, i) => ({ id: "b" + i, title: "Bookmark " + i, url: "https://example.com/" + i })) });
eq(big.length > 64 * 1024, true, "the test tree is larger than a keepalive request may be");

const s = mem();
M.keep(s, "w1", 7, big, 1000);
eq(M.pending(s, "w1"), { base: 7, body: big, at: 1000 }, "a large edit is kept whole");
eq(M.pending(s, "w2"), null, "another workspace keeps its own");
eq(M.decide(M.pending(s, "w1"), 7, "{}"), "resend", "nothing changed the workspace since: send it again");
eq(M.decide(M.pending(s, "w1"), 9, "{}"), "ask", "the workspace moved on: ask, never overwrite silently");
eq(M.decide(M.pending(s, "w1"), 9, big), "none", "the page already shows it: the save landed after all");
eq(M.decide(null, 7, "{}"), "none", "nothing kept");

M.keep(s, "w1", 8, "newer", 2000);
M.drop(s, "w1", big);
eq(M.pending(s, "w1")?.body, "newer", "confirming an older save keeps a newer edit made meanwhile");
M.drop(s, "w1", "newer");
eq(M.pending(s, "w1"), null, "confirming the kept edit forgets it");
M.keep(s, "w1", 8, "x"); M.drop(s, "w1");
eq(M.pending(s, "w1"), null, "drop with no body forgets whatever is kept");

// An edit the owner has to decide about is held aside, so the page's own next save cannot replace it.
const h = mem();
M.keep(h, "w1", 3, "stale edit", 500);
eq(M.hold(h, "w1")?.body, "stale edit", "holding returns the edit");
eq(M.pending(h, "w1"), null, "held aside: no longer where the page's saves write");
M.keep(h, "w1", 4, "the page's routine save", 600);
M.drop(h, "w1", "the page's routine save");
eq(M.held(h, "w1")?.body, "stale edit", "the page saving and confirming its own edit leaves the held one alone");
eq(M.hold(h, "w1")?.body, "stale edit", "nothing new to hold: the edit already held is returned");
M.keep(h, "w1", 5, "newer stale edit", 700);
eq(M.hold(h, "w1")?.body, "newer stale edit", "a newer unsent edit replaces the held one");
M.release(h, "w1");
eq(M.held(h, "w1"), null, "restored or discarded: nothing held");
eq(M.hold(h, "w1"), null, "nothing kept and nothing held");

const junk = mem(); junk.setItem("bf-unsent:w1", "{not json");
eq(M.pending(junk, "w1"), null, "an unreadable copy is no copy");
junk.setItem("bf-unsent:w1", JSON.stringify({ base: "7", body: 1 }));
eq(M.pending(junk, "w1"), null, "a copy of the wrong shape is no copy");
const refusing = { getItem() { throw new Error("blocked"); }, setItem() { throw new Error("quota"); }, removeItem() { throw new Error("blocked"); } };
M.keep(refusing, "w1", 1, "x"); M.drop(refusing, "w1", "x");
eq(M.pending(refusing, "w1"), null, "storage that refuses is no copy, and never throws");
console.log(`unsent: ${n} checks passed`);
