import assert from "node:assert/strict";
import test from "node:test";

import { createInvoice } from "../src/invoices.mjs";
import { createOrder } from "../src/orders.mjs";
import { validateLine } from "../src/validate.mjs";

test("validateLine returns null for a valid line", () => {
  assert.equal(validateLine({ sku: "A-1", quantity: 2, unitCents: 0 }), null);
});

test("validateLine reports each invalid shape with the existing message", () => {
  assert.equal(validateLine(null), "line must be an object");
  assert.equal(
    validateLine({ sku: "", quantity: 1, unitCents: 1 }),
    "sku is required",
  );
  assert.equal(
    validateLine({ sku: "A", quantity: 1.5, unitCents: 1 }),
    "quantity must be a positive integer",
  );
  assert.equal(
    validateLine({ sku: "A", quantity: 1, unitCents: -1 }),
    "unitCents must be a non-negative number",
  );
});

test("both entry points still throw the shared messages", () => {
  assert.throws(
    () => createOrder([{ sku: "A", quantity: 1, unitCents: -1 }]),
    /unitCents must be a non-negative number/,
  );
  assert.throws(
    () => createInvoice([{ sku: "A", quantity: 0, unitCents: 1 }]),
    /quantity must be a positive integer/,
  );
});
