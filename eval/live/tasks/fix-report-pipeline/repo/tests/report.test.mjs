import assert from "node:assert/strict";
import test from "node:test";

import { renderReport } from "../src/report/render.mjs";

test("report keeps every event, sorts descending and sums refunds", () => {
  const report = renderReport([
    { id: "a", amount: 10, kind: "charge" },
    { id: "b", amount: 25, kind: "charge" },
    { id: "c", amount: -15, kind: "refund" },
  ]);
  assert.equal(report, ["b: 25", "a: 10", "c: -15", "total: 20"].join("\n"));
});
