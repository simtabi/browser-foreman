// A save sent as the page closed, and a reload that came first (src/ts/save-mark.ts). Run: npm run test:web
import { build } from "esbuild";
import assert from "node:assert/strict";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const o = await build({ entryPoints: [join(here, "..", "ts", "save-mark.ts")], bundle: true, format: "esm", write: false, platform: "neutral" });
const M = await import("data:text/javascript;base64," + Buffer.from(o.outputFiles[0].text).toString("base64"));

const mem = () => { const m = new Map(); return { getItem: k => m.get(k) ?? null, setItem: (k, v) => m.set(k, String(v)), removeItem: k => m.delete(k) }; };
let n = 0;
const eq = (a, b, why) => { assert.deepEqual(a, b, why); n++; };

const s = mem();
M.markSending(s, "w1", 7);
eq(M.waitPast(s, "w1", 7), 7, "the page rendered the head the unanswered save was sent against: wait past it");
eq(M.waitPast(s, "w1", 7), null, "asked once: the mark is gone, so a save that failed cannot hold every later load");
M.markSending(s, "w1", 7);
eq(M.waitPast(s, "w1", 8), null, "the save landed before the page rendered");
M.markSending(s, "w1", 7);
eq(M.waitPast(s, "w2", 7), null, "another workspace's save is not this page's");
M.markSending(s, "w1", 7); M.markDone(s, "w1");
eq(M.waitPast(s, "w1", 7), null, "a save that was answered leaves no mark");
eq(M.waitPast({ getItem() { throw new Error("blocked"); }, setItem() { throw new Error("blocked"); }, removeItem() {} }, "w1", 7), null, "storage that refuses is no mark");
console.log(`save-mark: ${n} checks passed`);
