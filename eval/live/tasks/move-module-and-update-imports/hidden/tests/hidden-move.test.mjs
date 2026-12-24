import assert from "node:assert/strict";
import { access } from "node:fs/promises";
import path from "node:path";
import test from "node:test";

import { RETRY_CODES, withRetry as fromIndex } from "../src/index.mjs";
import { runJob } from "../src/jobs/runner.mjs";
import { withRetry as fromNewLocation } from "../src/lib/retry.mjs";

test("the moved module keeps its exports", async () => {
  assert.equal(typeof fromIndex, "function");
  assert.equal(typeof fromNewLocation, "function");
  assert.equal(RETRY_CODES.has("EAGAIN"), true);
  assert.equal(await runJob(async () => "done"), "done");
});

test("the old module file is gone", async () => {
  await assert.rejects(access(path.join(import.meta.dirname, "../src/legacy/retry.mjs")));
});
