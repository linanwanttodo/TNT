import assert from "node:assert/strict";
import test from "node:test";

import { createInvoice } from "../src/invoices.mjs";

test("createInvoice totals valid lines", () => {
  const invoice = createInvoice([{ sku: "B-2", quantity: 3, unitCents: 99 }]);
  assert.equal(invoice.totalCents, 297);
});

test("createInvoice rejects a missing sku", () => {
  assert.throws(
    () => createInvoice([{ sku: " ", quantity: 1, unitCents: 10 }]),
    /sku is required/,
  );
});
