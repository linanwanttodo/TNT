import assert from "node:assert/strict";
import test from "node:test";

import * as formatModule from "../src/format.mjs";
import * as indexModule from "../src/index.mjs";

test("formatCurrency is exported from the module and the barrel", () => {
  assert.equal(typeof formatModule.formatCurrency, "function");
  assert.equal(typeof indexModule.formatCurrency, "function");
  assert.equal(indexModule.formatCurrency(1234), "$12.34");
  assert.equal(indexModule.formatCurrency(500, "JPY"), "JPY 5.00");
});

test("the old export name is gone", () => {
  assert.equal("formatPrice" in formatModule, false);
  assert.equal("formatPrice" in indexModule, false);
});
