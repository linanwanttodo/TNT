import assert from "node:assert/strict";
import test from "node:test";

import { renderReceipt } from "../src/receipt.mjs";

test("receipt renders one row per line and a total", () => {
  const receipt = renderReceipt([
    { name: "pen", priceCents: 250, quantity: 2 },
    { name: "pad", priceCents: 100, quantity: 1 },
  ]);
  assert.equal(
    receipt,
    ["pen x2: $5.00", "pad x1: $1.00", "TOTAL: $6.00"].join("\n"),
  );
});
