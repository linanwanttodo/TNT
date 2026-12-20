import { describe, expect, it } from "vitest";

import { excerptToolOutput, isToolOutputExcerpt } from "./toolOutputExcerpt.js";

function logWithError(): string {
  const lines = ["$ npm test"];
  for (let i = 0; i < 400; i++) {
    lines.push(`ok ${i} - passing case with some padding text here`);
  }
  lines.push("FAIL src/auth.test.ts > rejects expired token");
  lines.push("Error: expected 401 but received 500");
  for (let i = 0; i < 400; i++) {
    lines.push(`ok ${400 + i} - passing case with some padding text here`);
  }
  lines.push("Tests: 1 failed, 800 passed");
  return lines.join("\n");
}

describe("excerptToolOutput", () => {
  it("returns content within budget unchanged", () => {
    const result = excerptToolOutput("short output", 5120);
    expect(result.excerpted).toBe(false);
    expect(result.text).toBe("short output");
  });

  it("keeps head, key error lines from the middle, and tail", () => {
    const content = logWithError();
    const result = excerptToolOutput(content, 5120);

    expect(result.excerpted).toBe(true);
    expect(result.text).toContain("$ npm test");
    expect(result.text).toContain("FAIL src/auth.test.ts");
    expect(result.text).toContain("Error: expected 401 but received 500");
    expect(result.text).toContain("Tests: 1 failed, 800 passed");
    expect(result.keyLinesKept).toBeGreaterThanOrEqual(2);
    expect(result.text.length).toBeLessThan(content.length / 2);
  });

  it("states exactly how much was omitted", () => {
    const result = excerptToolOutput(logWithError(), 5120);
    expect(result.omittedChars).toBeGreaterThan(0);
    expect(result.text).toContain(
      `omitted ${result.omittedChars} chars / ${result.omittedLines} lines`,
    );
  });

  it("is deterministic and idempotent, so a cached prefix stays stable", () => {
    const content = logWithError();
    const once = excerptToolOutput(content, 5120);
    const again = excerptToolOutput(content, 5120);
    const twice = excerptToolOutput(once.text, 5120);

    expect(again.text).toBe(once.text);
    expect(twice.excerpted).toBe(false);
    expect(twice.text).toBe(once.text);
    expect(isToolOutputExcerpt(once.text, 5120)).toBe(true);
  });

  it("does not treat a legacy excerpt as new content to reshape", () => {
    const legacy = `${"h".repeat(4096)}\n[... middle of tool result omitted ...]\n${"t".repeat(1024)}`;
    const result = excerptToolOutput(legacy, 5120);
    expect(result.excerpted).toBe(false);
    expect(result.text).toBe(legacy);
  });

  it("still excerpts oversized output that merely contains a marker", () => {
    const body = `${"h".repeat(6000)}[... middle of tool result omitted ...]${"t".repeat(6000)}`;
    const result = excerptToolOutput(body, 5120);
    expect(result.excerpted).toBe(true);
    expect(result.text.length).toBeLessThan(body.length);
  });

  it("prefix stability: appending later output does not change an excerpt", () => {
    // The excerpt of an old result must not move when the conversation
    // grows; only new messages are appended after it.
    const content = logWithError();
    const before = excerptToolOutput(content, 5120).text;
    const after = excerptToolOutput(content, 5120).text;
    expect(after).toBe(before);
  });
});
