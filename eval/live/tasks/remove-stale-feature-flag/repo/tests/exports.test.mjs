import assert from "node:assert/strict";
import test from "node:test";

import { exportRoute } from "../src/api/routes.mjs";
import { renderCsv } from "../src/export/csv.mjs";
import { renderJson } from "../src/export/json.mjs";
import { renderTsv } from "../src/export/tsv.mjs";
import { renderXml } from "../src/export/xml.mjs";
import { summarizeExport } from "../src/reports/summary.mjs";

test("csv keeps the enabled legacy layout", () => {
  assert.equal(renderCsv([["a", "b"], ["c", "d"]]), "a,b\nc,d");
});

test("json keeps the enabled legacy layout", () => {
  assert.equal(renderJson([{ id: 1 }]), JSON.stringify([{ id: 1 }]));
});

test("xml keeps the enabled legacy layout", () => {
  assert.equal(
    renderXml([["x"]]),
    "<rows>\n  <row><cell>x</cell></row>\n</rows>",
  );
});

test("tsv still follows the v10 flag", () => {
  assert.equal(renderTsv([["1", "2"]]), "1\t2");
});

test("route and summary keep the enabled behavior", () => {
  assert.deepEqual(exportRoute("csv", [["a"]]), { status: 200, body: "a" });
  assert.deepEqual(exportRoute("json", []), { status: 404, body: "unsupported" });
  assert.equal(summarizeExport([{}, {}]), "2 rows");
});
