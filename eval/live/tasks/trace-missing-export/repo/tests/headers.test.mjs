import assert from "node:assert/strict";
import test from "node:test";

import { parseRetryAfter } from "../src/index.mjs";

test("delta seconds are parsed", () => {
  assert.equal(parseRetryAfter("12"), 12);
});

test("empty values have no retry delay", () => {
  assert.equal(parseRetryAfter(""), null);
  assert.equal(parseRetryAfter(null), null);
});
