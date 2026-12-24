import assert from "node:assert/strict";
import test from "node:test";

import { parseRetryAfter } from "../src/index.mjs";

test("whitespace and invalid values are handled", () => {
  assert.equal(parseRetryAfter("  7 "), 7);
  assert.equal(parseRetryAfter("soon"), null);
});

test("HTTP dates resolve to seconds from now", () => {
  const future = new Date(Date.now() + 10_000).toUTCString();
  const seconds = parseRetryAfter(future);
  assert.equal(seconds >= 8 && seconds <= 10, true);
  const past = new Date(Date.now() - 10_000).toUTCString();
  assert.equal(parseRetryAfter(past), 0);
});
