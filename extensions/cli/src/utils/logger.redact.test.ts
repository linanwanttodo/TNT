import * as fs from "fs";
import * as os from "os";
import * as path from "path";

import { describe, expect, it, vi } from "vitest";

import { redactSensitiveText, redactSensitiveValue } from "./logger.js";

describe("log redaction", () => {
  it("masks credential-shaped text but keeps ordinary content", () => {
    const text = redactSensitiveText(
      "Authorization: Bearer abcdefgh1234; key sk-live-abcdefgh; model gpt-4",
    );
    expect(text).toContain("Authorization: Bearer [REDACTED]");
    expect(text).toContain("[REDACTED]");
    expect(text).toContain("model gpt-4");
    expect(text).not.toContain("sk-live-abcdefgh");
  });

  it("masks sensitive metadata keys recursively", () => {
    const redacted = redactSensitiveValue({
      apiKey: "secret",
      nested: { password: "pw", name: "ok", token: "t" },
      headers: { Authorization: "Bearer xyz" },
      list: ["sk-live-abcdefgh", "plain"],
    }) as any;
    expect(redacted.apiKey).toBe("[REDACTED]");
    expect(redacted.nested.password).toBe("[REDACTED]");
    expect(redacted.nested.token).toBe("[REDACTED]");
    expect(redacted.nested.name).toBe("ok");
    expect(redacted.headers.Authorization).toBe("[REDACTED]");
    expect(redacted.list[0]).toBe("[REDACTED]");
    expect(redacted.list[1]).toBe("plain");
  });

  it("writes redacted content to the log file", async () => {
    const home = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-log-redact-"));
    const previous = process.env.TNT_GLOBAL_DIR;
    process.env.TNT_GLOBAL_DIR = home;
    vi.resetModules();

    try {
      const { logger, closeLogs } = await import("./logger.js");
      logger.info("request with Bearer abcdefgh1234", {
        apiKey: "top-secret-key",
        url: "https://example.test/v1?api_key=query-secret&model=x",
      });
      const logFile = path.join(home, "logs", "tnt.log");
      const deadline = Date.now() + 2000;
      while (!fs.existsSync(logFile) && Date.now() < deadline) {
        await new Promise((resolve) => setTimeout(resolve, 20));
      }
      await closeLogs();
      const contents = fs.readFileSync(logFile, "utf-8");
      expect(contents).not.toContain("top-secret-key");
      expect(contents).not.toContain("query-secret");
      expect(contents).not.toContain("abcdefgh1234");
      expect(contents).toContain("[REDACTED]");
    } finally {
      if (previous === undefined) {
        delete process.env.TNT_GLOBAL_DIR;
      } else {
        process.env.TNT_GLOBAL_DIR = previous;
      }
      fs.rmSync(home, { recursive: true, force: true });
      vi.resetModules();
    }
  });
});
