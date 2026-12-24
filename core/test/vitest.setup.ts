import fs from "fs";
import os from "os";
import path from "path";
import { TextDecoder, TextEncoder } from "util";

import fetch, { Request, Response } from "node-fetch";
import { beforeAll } from "vitest";

// Fallback isolation for suites that run without the global setup or forget to
// set TNT_GLOBAL_DIR themselves: never resolve the global directory against the
// developer's real ~/.tnt.
if (!process.env.TNT_GLOBAL_DIR) {
  const fallbackDir = fs.mkdtempSync(
    path.join(os.tmpdir(), "tnt-core-test-fallback-"),
  );
  process.env.TNT_GLOBAL_DIR = fallbackDir;
  process.on("exit", () => {
    try {
      fs.rmSync(fallbackDir, { recursive: true, force: true });
    } catch {
      // Ignore cleanup errors on exit.
    }
  });
}

beforeAll(() => {
  // @ts-ignore
  globalThis.fetch = fetch;
  // @ts-ignore
  globalThis.Request = Request;
  // @ts-ignore
  globalThis.Response = Response;
  globalThis.TextEncoder = TextEncoder;
  // @ts-ignore
  globalThis.TextDecoder = TextDecoder;
});
