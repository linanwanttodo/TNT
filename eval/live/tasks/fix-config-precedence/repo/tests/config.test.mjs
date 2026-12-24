import assert from "node:assert/strict";
import test from "node:test";

import { loadConfig } from "../src/config/load.mjs";

test("env port keeps the default host and cache settings", () => {
  const config = loadConfig({}, { PORT: "9000" });
  assert.deepEqual(config.server, { host: "127.0.0.1", port: 9000 });
  assert.deepEqual(config.cache, { ttlSeconds: 60, maxEntries: 100 });
});

test("file values override defaults and env overrides file values", () => {
  const config = loadConfig(
    { server: { host: "0.0.0.0" }, cache: { ttlSeconds: 30 } },
    { CACHE_TTL: "15" },
  );
  assert.deepEqual(config.server, { host: "0.0.0.0", port: 8080 });
  assert.deepEqual(config.cache, { ttlSeconds: 15, maxEntries: 100 });
});

test("DEBUG=false is false, not truthy", () => {
  assert.equal(loadConfig({}, { DEBUG: "false" }).debug, false);
  assert.equal(loadConfig({}, { DEBUG: "true" }).debug, true);
});

test("defaults are not mutated", () => {
  const first = loadConfig({ server: { port: 1 } }, {});
  const second = loadConfig({}, {});
  assert.equal(first.server.port, 1);
  assert.equal(second.server.port, 8080);
});
