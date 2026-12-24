import assert from "node:assert/strict";
import test from "node:test";

import { confirmationSubject } from "../src/email.mjs";

test("confirmation subject includes the order total", () => {
  const subject = confirmationSubject([
    { name: "pen", priceCents: 750, quantity: 2 },
  ]);
  assert.equal(subject, "Order confirmed: $15.00");
});
