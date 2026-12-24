import assert from "node:assert/strict";
import test from "node:test";

import { runJob } from "../src/jobs/runner.mjs";

test("runJob passes through the resolved value", async () => {
  assert.equal(await runJob(async () => 42), 42);
});
