import assert from "node:assert/strict";
import test from "node:test";

import { exportRoute } from "../src/api/routes.mjs";
import { renderCsv } from "../src/export/csv.mjs";
import { renderJson } from "../src/export/json.mjs";
import { renderTsv } from "../src/export/tsv.mjs";
import { FLAGS } from "../src/features/flags.mjs";
import { summarizeExport } from "../src/reports/summary.mjs";

test("the dead flag is removed from the flag table", () => {
  assert.equal("LEGACY_EXPORT_V1" in FLAGS, false);
  assert.equal(FLAGS.LEGACY_EXPORT_V10, true);
});

test("behavior stays on the previously enabled path", () => {
  assert.equal(renderCsv([["A", "B"]]), "A,B");
  assert.equal(renderJson([{ id: 7 }]), JSON.stringify([{ id: 7 }]));
  assert.equal(summarizeExport([{}]), "1 rows");
  assert.deepEqual(exportRoute("csv", [["x"]]), { status: 200, body: "x" });
  assert.equal(renderTsv([["a", "b"]]), "a\tb");
});
