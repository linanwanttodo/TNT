import assert from "node:assert/strict";
import test from "node:test";

import { readEnv } from "../src/config/env.mjs";
import { loadConfig } from "../src/config/load.mjs";

test("boolean env flags accept common spellings", () => {
  assert.equal(readEnv({ DEBUG: "0" }).debug, false);
  assert.equal(readEnv({ DEBUG: "no" }).debug, false);
  assert.equal(readEnv({ DEBUG: "1" }).debug, true);
  assert.equal(readEnv({ DEBUG: "yes" }).debug, true);
  assert.equal("debug" in readEnv({}), false);
});

test("nested overrides merge at every level", () => {
  const config = loadConfig(
    { cache: { maxEntries: 5 }, debug: true },
    { PORT: "7000", CACHE_TTL: "9", DEBUG: "false" },
  );
  assert.deepEqual(config, {
    server: { host: "127.0.0.1", port: 7000 },
    cache: { ttlSeconds: 9, maxEntries: 5 },
    debug: false,
  });
});
