// The counts above a workspace's history (src/ts/history-progress.ts). Run: npm run test:web
import { build } from "esbuild";
import assert from "node:assert/strict";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const o = await build({ entryPoints: [join(here, "..", "ts", "history-progress.ts")], bundle: true, format: "esm", write: false, platform: "neutral" });
const M = await import("data:text/javascript;base64," + Buffer.from(o.outputFiles[0].text).toString("base64"));

let n = 0;
const eq = (a, b, why) => { assert.equal(a, b, why); n++; };
const h = ops => ops.map((op, i) => ({ seq: i + 1, op }));

eq(M.progress(h(["import"]), 1), "1 change kept · now at #1", "one change, nothing undone");
eq(M.progress(h(["import", "edit", "undo", "redo", "rollback", "undo"]), 6), "6 changes kept · now at #6 · 2 undone · 1 redone · 1 went back", "each kind counted");
eq(M.progress([], 0), "0 changes kept · now at #0", "an empty history");
console.log(`history-progress: ${n} checks passed`);
