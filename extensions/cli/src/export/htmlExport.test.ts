import fs from "fs";
import os from "os";
import path from "path";

import { getLocale, setLocale } from "core/i18n/index.js";
import type { Session } from "core/index.js";
import { afterAll, beforeAll, describe, expect, it } from "vitest";

import {
  HtmlExportError,
  htmlExportFileName,
  writeSessionHtml,
} from "./htmlExport.js";

function session(overrides: Partial<Session> = {}): Session {
  return {
    sessionId: "11111111-2222-3333-4444-555555555555",
    title: "Demo session",
    workspaceDirectory: "/work/tnt",
    history: [
      { message: { role: "user", content: "hello" }, contextItems: [] },
    ],
    ...overrides,
  };
}

describe("htmlExportFileName", () => {
  it("names the file after the title and the session", () => {
    expect(htmlExportFileName(session())).toBe(
      "tnt-session-demo-session-11111111.html",
    );
  });

  it("falls back to untitled for a title with no ASCII words", () => {
    expect(htmlExportFileName(session({ title: "会话导出" }))).toBe(
      "tnt-session-untitled-11111111.html",
    );
  });

  it("keeps the name inside a sane length", () => {
    const long = htmlExportFileName(
      session({ title: "a very long title ".repeat(10) }),
    );
    expect(long.length).toBeLessThan(80);
    expect(long).not.toContain("--");
  });
});

describe("writeSessionHtml", () => {
  const originalLocale = getLocale();
  let directory = "";

  beforeAll(() => {
    setLocale("en");
    directory = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-export-"));
  });

  afterAll(() => {
    setLocale(originalLocale);
    fs.rmSync(directory, { recursive: true, force: true });
  });

  it("writes a self-contained document to the given path", () => {
    const target = path.join(directory, "session.html");
    const written = writeSessionHtml(session(), target, {
      exportedAt: new Date("2026-01-02T03:04:05.000Z"),
    });
    expect(written).toBe(target);
    const html = fs.readFileSync(written, "utf8");
    expect(html.startsWith("<!DOCTYPE html>")).toBe(true);
    expect(html).toContain("hello");
    expect(html).not.toMatch(/<script[^>]+src=/i);
  });

  it("resolves a relative path against the working directory", () => {
    const written = writeSessionHtml(session(), "relative.html");
    expect(path.isAbsolute(written)).toBe(true);
    expect(written.endsWith("relative.html")).toBe(true);
    fs.rmSync(written, { force: true });
  });

  it("reports a directory that does not exist", () => {
    const target = path.join(directory, "missing", "session.html");
    expect(() => writeSessionHtml(session(), target)).toThrow(HtmlExportError);
    expect(() => writeSessionHtml(session(), target)).toThrow(/does not exist/);
  });

  it("reports a path that is a directory", () => {
    const target = path.join(directory, "as-directory.html");
    fs.mkdirSync(target);
    try {
      expect(() => writeSessionHtml(session(), target)).toThrow(
        /is a directory/,
      );
    } finally {
      fs.rmSync(target, { recursive: true, force: true });
    }
  });

  it("reports a directory it may not write into", () => {
    // A Windows runner ignores the mode bits, and root reads through them.
    if (process.platform === "win32" || process.getuid?.() === 0) {
      return;
    }
    const locked = path.join(directory, "locked");
    fs.mkdirSync(locked);
    fs.chmodSync(locked, 0o500);
    try {
      expect(() =>
        writeSessionHtml(session(), path.join(locked, "session.html")),
      ).toThrow(/no permission/);
    } finally {
      fs.chmodSync(locked, 0o700);
      fs.rmSync(locked, { recursive: true, force: true });
    }
  });
});
