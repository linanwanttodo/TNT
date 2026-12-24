import assert from "node:assert/strict";
import test from "node:test";

import { withRetry } from "../src/index.mjs";

test("withRetry retries transient failures", async () => {
  let calls = 0;
  const result = await withRetry(async () => {
    calls += 1;
    if (calls < 3) {
      const error = new Error("reset");
      error.code = "ECONNRESET";
      throw error;
    }
    return "ok";
  });
  assert.equal(result, "ok");
  assert.equal(calls, 3);
});

test("withRetry gives up after the attempt budget", async () => {
  let calls = 0;
  await assert.rejects(
    withRetry(async () => {
      calls += 1;
      const error = new Error("timeout");
      error.code = "ETIMEDOUT";
      throw error;
    }, { attempts: 2 }),
    /timeout/,
  );
  assert.equal(calls, 2);
});
