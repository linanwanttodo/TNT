import assert from "node:assert/strict";
import test from "node:test";

import { cartSummary } from "../src/cart.mjs";

test("cart summary reports count, total and cheapest line", () => {
  const summary = cartSummary([
    { name: "pen", priceCents: 250, quantity: 2 },
    { name: "pad", priceCents: 100, quantity: 1 },
  ]);
  assert.equal(summary, "items=2 total=$6.00 cheapest=$1.00");
});

test("empty cart stays readable", () => {
  assert.equal(cartSummary([]), "items=0 total=$0.00 cheapest=$0.00");
});
