import fs from "fs";
import os from "os";
import path from "path";

import { afterEach, beforeEach, describe, expect, it } from "vitest";

import {
  collectDoctorReport,
  doctorCommand,
  formatBytes,
  formatDoctorReport,
} from "./doctor.js";

const DAY = 24 * 60 * 60 * 1000;
const NOW = Date.parse("2026-12-19T12:00:00.000Z");

describe("tnt doctor", () => {
  let root: string;

  beforeEach(() => {
    root = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-doctor-"));
  });

  afterEach(() => {
    fs.rmSync(root, { recursive: true, force: true });
  });

  function cliSession(id: string, updatedAtMs: number, bytes = 64): string {
    const dir = path.join(root, "sessions", id);
    fs.mkdirSync(dir, { recursive: true });
    fs.writeFileSync(path.join(dir, "session.jsonl"), "x".repeat(bytes));
    fs.writeFileSync(
      path.join(dir, "meta.json"),
      JSON.stringify({
        sessionId: id,
        title: `title-${id}`,
        updatedAt: new Date(updatedAtMs).toISOString(),
      }),
    );
    const when = new Date(updatedAtMs);
    for (const name of ["session.jsonl", "meta.json"]) {
      fs.utimesSync(path.join(dir, name), when, when);
    }
    fs.utimesSync(dir, when, when);
    return dir;
  }

  function seedLayout() {
    cliSession("old", NOW - 100 * DAY, 2048);
    cliSession("young", NOW - DAY, 512);
    for (const dir of ["index", "dev_data", "logs", "plugins", "trash"]) {
      fs.mkdirSync(path.join(root, dir), { recursive: true });
      fs.writeFileSync(path.join(root, dir, "blob.bin"), "x".repeat(100));
    }
    fs.writeFileSync(path.join(root, "settings.json"), "{}");
  }

  it("reports directory sizes, largest sessions, and recommendations", async () => {
    seedLayout();
    const report = await collectDoctorReport(root, NOW);

    const byName = new Map(report.directories.map((d) => [d.name, d]));
    expect(byName.get("sessions")?.present).toBe(true);
    expect(byName.get("sessions")?.sizeBytes).toBeGreaterThan(2048);
    expect(byName.get("dev_data")?.sizeBytes).toBe(100);
    expect(byName.get("attachments")?.present).toBe(false);
    expect(report.totalBytes).toBeGreaterThan(0);
    expect(report.sessions.count).toBe(2);
    expect(report.sessions.largest[0].id).toBe("old");
    expect(report.retention.enabled).toBe(true);
    expect(report.retention.wouldRemoveSessions.map((s) => s.id)).toEqual([
      "old",
    ]);
    expect(
      report.recommendations.some((r) => r.includes("doctor --clean")),
    ).toBe(true);

    const text = formatDoctorReport(report);
    expect(text).toContain("sessions");
    expect(text).toContain("Recommendations:");
  });

  it("--json output is machine-readable with the documented shape", async () => {
    seedLayout();
    const lines: string[] = [];
    const outcome = await doctorCommand({
      root,
      now: NOW,
      json: true,
      write: (text) => lines.push(text),
    });
    const parsed = JSON.parse(lines.join("\n")) as Record<string, unknown>;
    expect(parsed.root).toBe(root);
    expect(Array.isArray(parsed.directories)).toBe(true);
    expect(Array.isArray(parsed.recommendations)).toBe(true);
    const sessions = parsed.sessions as Record<string, unknown>;
    expect(sessions.count).toBe(2);
    const retention = parsed.retention as Record<string, unknown>;
    expect(retention.enabled).toBe(true);
    expect(outcome.cleaned).toBe(false);
  });

  it("--clean --yes moves expired sessions to trash, sparing active ones", async () => {
    const old = cliSession("old", NOW - 100 * DAY);
    const active = cliSession("active", NOW - 100 * DAY);
    // Recently modified: the activity window protects it even though its
    // metadata says it is ancient.
    const recent = new Date(NOW - 10 * 60 * 1000);
    fs.utimesSync(path.join(active, "session.jsonl"), recent, recent);

    const lines: string[] = [];
    const outcome = await doctorCommand({
      root,
      now: NOW,
      clean: true,
      yes: true,
      write: (text) => lines.push(text),
    });

    expect(outcome.cleaned).toBe(true);
    expect(outcome.cleanResult?.sessions.removed.map((r) => r.id)).toEqual([
      "old",
    ]);
    expect(fs.existsSync(old)).toBe(false);
    expect(fs.existsSync(active)).toBe(true);
    const trashed = fs.readdirSync(path.join(root, "trash", "sessions"));
    expect(trashed.some((name) => name.endsWith("-old"))).toBe(true);
    expect(lines.join("\n")).toContain("Cleaned:");
  });

  it("--clean without --yes in JSON mode only reports the plan", async () => {
    const old = cliSession("old", NOW - 100 * DAY);
    const lines: string[] = [];
    const outcome = await doctorCommand({
      root,
      now: NOW,
      clean: true,
      json: true,
      write: (text) => lines.push(text),
    });
    expect(outcome.cleaned).toBe(false);
    expect(outcome.needsConfirmation).toBe(true);
    expect(fs.existsSync(old)).toBe(true);
    const parsed = JSON.parse(lines.join("\n")) as {
      needsConfirmation?: boolean;
      clean?: { dryRun?: boolean };
    };
    expect(parsed.needsConfirmation).toBe(true);
    expect(parsed.clean?.dryRun).toBe(true);
  });

  it("--clean asks first on a TTY and honours a no", async () => {
    const old = cliSession("old", NOW - 100 * DAY);
    const lines: string[] = [];
    const outcome = await doctorCommand({
      root,
      now: NOW,
      clean: true,
      isTTY: true,
      confirm: async () => false,
      write: (text) => lines.push(text),
    });
    expect(outcome.cleaned).toBe(false);
    expect(fs.existsSync(old)).toBe(true);
    expect(lines.join("\n")).toContain("Cleanup plan:");
    expect(lines.join("\n")).toContain("Aborted");
  });

  it("--clean with nothing to do says so and changes nothing", async () => {
    cliSession("young", NOW - DAY);
    const lines: string[] = [];
    const outcome = await doctorCommand({
      root,
      now: NOW,
      clean: true,
      yes: true,
      write: (text) => lines.push(text),
    });
    expect(outcome.cleaned).toBe(false);
    expect(lines.join("\n")).toContain("Nothing to clean");
    expect(fs.existsSync(path.join(root, "trash"))).toBe(false);
  });

  it("index orphan estimate reads the database read-only", async () => {
    const indexDir = path.join(root, "index");
    fs.mkdirSync(indexDir, { recursive: true });
    const sqlitePath = path.join(indexDir, "index.sqlite");
    const sqlite3 = (await import("sqlite3")).default;
    await new Promise<void>((resolve, reject) => {
      const db = new sqlite3.Database(sqlitePath);
      db.serialize(() => {
        db.run(
          "CREATE TABLE chunks (id INTEGER PRIMARY KEY, cacheKey TEXT, " +
            "path TEXT, idx INTEGER, startLine INTEGER, endLine INTEGER, " +
            "content TEXT)",
        );
        db.run(
          "CREATE TABLE chunk_tags (id INTEGER PRIMARY KEY, tag TEXT, " +
            "chunkId INTEGER)",
        );
        // Two rows for the same (cacheKey, idx): the duplicate a delete
        // that removes only the first match leaves behind.
        db.run("INSERT INTO chunks VALUES (1, 'k', 'a.ts', 0, 1, 2, 'x')");
        db.run("INSERT INTO chunks VALUES (2, 'k', 'a.ts', 0, 1, 2, 'x')");
        db.run("INSERT INTO chunk_tags VALUES (1, 't', 1)");
        db.run("INSERT INTO chunk_tags VALUES (2, 't', 999)");
        db.close((error) => (error ? reject(error) : resolve()));
      });
    });
    const before = fs.statSync(sqlitePath).mtimeMs;

    const report = await collectDoctorReport(root, NOW);
    expect(report.index.present).toBe(true);
    expect(report.index.tables?.chunks).toBe(2);
    expect(report.index.orphanEstimate).toEqual({
      danglingChunkTags: 1,
      duplicateChunks: 1,
    });
    expect(fs.statSync(sqlitePath).mtimeMs).toBe(before);
    expect(report.recommendations.some((r) => r.includes("orphaned"))).toBe(
      true,
    );
  });

  it("a corrupt index database degrades to sizes plus a note", async () => {
    const indexDir = path.join(root, "index");
    fs.mkdirSync(indexDir, { recursive: true });
    fs.writeFileSync(path.join(indexDir, "index.sqlite"), "not a database");
    const report = await collectDoctorReport(root, NOW);
    expect(report.index.present).toBe(true);
    expect(report.index.sqliteBytes).toBeGreaterThan(0);
    expect(report.index.note).toContain("not readable");
    // The database handle must be closed before the report returns; Windows
    // refuses to remove a directory whose sqlite file is still open.
    expect(() =>
      fs.rmSync(root, { recursive: true, force: true }),
    ).not.toThrow();
    fs.mkdirSync(root, { recursive: true });
  });

  it("formatBytes picks readable units", () => {
    expect(formatBytes(512)).toBe("512 B");
    expect(formatBytes(2048)).toBe("2 KiB");
    expect(formatBytes(50 * 1024 * 1024)).toBe("50 MiB");
    expect(formatBytes(2 * 1024 ** 3)).toBe("2 GiB");
  });

  it("--clean does not promise expired attachments it cannot delete", async () => {
    const dir = path.join(root, "attachments");
    fs.mkdirSync(dir, { recursive: true });
    const expired = path.join(dir, "expired.png");
    fs.writeFileSync(expired, "x".repeat(10));
    const when = new Date(NOW - 100 * DAY);
    fs.utimesSync(expired, when, when);

    const lines: string[] = [];
    const outcome = await doctorCommand({
      root,
      now: NOW,
      clean: true,
      yes: true,
      write: (text) => lines.push(text),
    });
    // No reference provider is registered, so nothing here is cleanable:
    // the plan must say so instead of listing the attachment and then
    // deleting nothing.
    expect(outcome.cleaned).toBe(false);
    expect(lines.join("\n")).toContain("Nothing to clean");
    expect(lines.join("\n")).not.toContain("expired file(s)");
    expect(fs.existsSync(expired)).toBe(true);
  });
});
