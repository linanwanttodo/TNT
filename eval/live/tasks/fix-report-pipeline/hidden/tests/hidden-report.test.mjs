import assert from "node:assert/strict";
import test from "node:test";

import { collectEntries } from "../src/report/collect.mjs";
import { renderReport } from "../src/report/render.mjs";
import { sortByAmount } from "../src/report/sort.mjs";

test("collect keeps the final event", () => {
  assert.equal(collectEntries([{ id: "x", amount: 1, kind: "charge" }]).length, 1);
});

test("sort is numeric and descending", () => {
  const sorted = sortByAmount([
    { id: "a", amount: 2 },
    { id: "b", amount: 11 },
    { id: "c", amount: 5 },
  ]);
  assert.deepEqual(sorted.map((entry) => entry.id), ["b", "c", "a"]);
});

test("an empty report only carries the zero total", () => {
  assert.equal(renderReport([]), "total: 0");
});
