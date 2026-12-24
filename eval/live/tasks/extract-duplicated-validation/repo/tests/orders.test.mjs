import assert from "node:assert/strict";
import test from "node:test";

import { createOrder } from "../src/orders.mjs";

test("createOrder totals valid lines", () => {
  const order = createOrder([{ sku: "A-1", quantity: 2, unitCents: 150 }]);
  assert.equal(order.totalCents, 300);
});

test("createOrder rejects an empty line list", () => {
  assert.throws(() => createOrder([]), /order needs at least one line/);
});

test("createOrder rejects a bad quantity", () => {
  assert.throws(
    () => createOrder([{ sku: "A-1", quantity: 0, unitCents: 150 }]),
    /quantity must be a positive integer/,
  );
});
