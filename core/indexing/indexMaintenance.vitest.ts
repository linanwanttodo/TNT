import * as fs from "node:fs";
import * as os from "node:os";
import * as path from "node:path";

import { open } from "sqlite";
import sqlite3 from "sqlite3";
import { afterEach, beforeEach, describe, expect, it } from "vitest";

import {
  MAX_INDEX_BYTES,
  maybeRunIndexMaintenance,
  measureIndexDirBytes,
  resolveIndexMaxBytes,
  resolveIndexTtlMs,
  runIndexMaintenance,
  STALE_INDEX_TTL_MS,
} from "./indexMaintenance";
import { DatabaseConnection } from "./refreshIndex";
import { tagToString } from "./utils";

const NOW = 1_800_000_000_000;
const DAY = 24 * 60 * 60 * 1000;

describe("indexMaintenance", () => {
  let indexDir: string;

  beforeEach(() => {
    indexDir = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-index-maint-"));
  });

  afterEach(() => {
    fs.rmSync(indexDir, { recursive: true, force: true });
  });

  function makeTable(name: string, bytes: number, mtimeMs: number): string {
    const dir = path.join(indexDir, "lancedb", `${name}.lance`);
    fs.mkdirSync(dir, { recursive: true });
    const file = path.join(dir, "data.lance");
    fs.writeFileSync(file, Buffer.alloc(bytes));
    const when = new Date(mtimeMs);
    fs.utimesSync(file, when, when);
    fs.utimesSync(dir, when, when);
    return dir;
  }

  it("does not create a missing index directory", async () => {
    const missing = path.join(indexDir, "nope");
    const report = await runIndexMaintenance({ indexDir: missing, now: NOW });
    expect(report.removedTables).toEqual([]);
    expect(fs.existsSync(missing)).toBe(false);
    expect(
      await maybeRunIndexMaintenance(missing, async () => ({}), NOW),
    ).toBeNull();
    expect(fs.existsSync(missing)).toBe(false);
  });

  it("deletes tables untouched past the TTL but spares active and recent ones", async () => {
    const stale = makeTable("stale-branch", 100, NOW - 31 * DAY);
    const activeOld = makeTable("active", 100, NOW - 90 * DAY);
    const recent = makeTable("recent", 100, NOW - 1 * DAY);
    const docs = makeTable("docsOldModel", 100, NOW - 40 * DAY);

    const report = await runIndexMaintenance({
      indexDir,
      now: NOW,
      activeTableNames: ["active"],
      protectedTablePrefixes: ["docs"],
    });

    expect(report.removedTables).toEqual(["stale-branch"]);
    expect(fs.existsSync(stale)).toBe(false);
    expect(fs.existsSync(activeOld)).toBe(true);
    expect(fs.existsSync(recent)).toBe(true);
    expect(fs.existsSync(docs)).toBe(true);
  });

  it("enforces the size cap oldest-first and reports overCap when only active tables remain", async () => {
    makeTable("active", 1000, NOW - 1 * DAY);
    const older = makeTable("older", 1000, NOW - 5 * DAY);
    const newer = makeTable("newer", 1000, NOW - 2 * DAY);

    const report = await runIndexMaintenance({
      indexDir,
      now: NOW,
      maxBytes: 1500,
      activeTableNames: ["active"],
    });

    // Both non-active tables go (3000 -> 1000); active is never deleted.
    expect(report.removedTables).toEqual(["older", "newer"]);
    expect(fs.existsSync(older)).toBe(false);
    expect(fs.existsSync(newer)).toBe(false);
    expect(report.overCap).toBe(false);

    const over = await runIndexMaintenance({
      indexDir,
      now: NOW,
      maxBytes: 10,
      activeTableNames: ["active"],
    });
    expect(over.removedTables).toEqual([]);
    expect(over.overCap).toBe(true);
  });

  it("cleans stale tag pairs, orphan chunks/FTS rows, and vacuums", async () => {
    const dbPath = path.join(indexDir, "index.sqlite");
    const db: DatabaseConnection = await open({
      filename: dbPath,
      driver: sqlite3.Database,
    });
    try {
      await db.exec("PRAGMA journal_mode=WAL;");
      await db.exec(`CREATE TABLE tag_catalog (
        id INTEGER PRIMARY KEY AUTOINCREMENT, dir TEXT, branch TEXT,
        artifactId TEXT, path TEXT, cacheKey TEXT, lastUpdated INTEGER)`);
      await db.exec(`CREATE TABLE global_cache (
        id INTEGER PRIMARY KEY AUTOINCREMENT, cacheKey TEXT, dir TEXT,
        branch TEXT, artifactId TEXT)`);
      await db.exec(`CREATE TABLE chunks (
        id INTEGER PRIMARY KEY AUTOINCREMENT, cacheKey TEXT, path TEXT,
        idx INTEGER, startLine INTEGER, endLine INTEGER, content TEXT)`);
      await db.exec(`CREATE TABLE chunk_tags (
        id INTEGER PRIMARY KEY AUTOINCREMENT, tag TEXT, chunkId INTEGER)`);
      await db.exec(
        `CREATE VIRTUAL TABLE fts USING fts5(path, content, tokenize='trigram')`,
      );
      await db.exec(`CREATE TABLE fts_metadata (
        id INTEGER PRIMARY KEY, path TEXT, cacheKey TEXT, chunkId INTEGER)`);

      const staleTag = tagToString({
        directory: "/old/ws",
        branch: "feature",
        artifactId: "chunks",
      });
      const activeTag = tagToString({
        directory: "/ws",
        branch: "main",
        artifactId: "chunks",
      });
      // Stale pair (past TTL, not active) and active pair.
      await db.run(
        "INSERT INTO tag_catalog (dir, branch, artifactId, path, cacheKey, lastUpdated) VALUES (?, ?, ?, ?, ?, ?)",
        ["/old/ws", "feature", "chunks", "/old/ws/a.ts", "k1", NOW - 40 * DAY],
      );
      await db.run(
        "INSERT INTO tag_catalog (dir, branch, artifactId, path, cacheKey, lastUpdated) VALUES (?, ?, ?, ?, ?, ?)",
        ["/ws", "main", "chunks", "/ws/a.ts", "k2", NOW - 40 * DAY],
      );
      await db.run(
        "INSERT INTO global_cache (cacheKey, dir, branch, artifactId) VALUES (?, ?, ?, ?)",
        ["k1", "/old/ws", "feature", "chunks"],
      );
      await db.run(
        "INSERT INTO global_cache (cacheKey, dir, branch, artifactId) VALUES (?, ?, ?, ?)",
        ["orphan", "/nowhere", "main", "chunks"],
      );

      const insertChunk = async (cacheKey: string, content: string) => {
        const { lastID } = await db.run(
          "INSERT INTO chunks (cacheKey, path, idx, startLine, endLine, content) VALUES (?, ?, 0, 0, 1, ?)",
          [cacheKey, `/ws/${cacheKey}.ts`, content],
        );
        return lastID!;
      };
      const staleChunk = await insertChunk("k1", "stale content here");
      const activeChunk = await insertChunk("k2", "active content here");
      const orphanChunk = await insertChunk("k3", "orphan content here");
      await db.run("INSERT INTO chunk_tags (tag, chunkId) VALUES (?, ?)", [
        staleTag,
        staleChunk,
      ]);
      await db.run("INSERT INTO chunk_tags (tag, chunkId) VALUES (?, ?)", [
        activeTag,
        activeChunk,
      ]);
      for (const [chunkId, content] of [
        [staleChunk, "stale content here"],
        [activeChunk, "active content here"],
        [orphanChunk, "orphan content here"],
      ] as const) {
        const { lastID } = await db.run(
          "INSERT INTO fts (path, content) VALUES (?, ?)",
          ["/ws/a.ts", content],
        );
        await db.run(
          "INSERT INTO fts_metadata (id, path, cacheKey, chunkId) VALUES (?, ?, ?, ?)",
          [lastID, "/ws/a.ts", "k", chunkId],
        );
      }
      // Bulk that is then deleted, so VACUUM has a freelist to reclaim.
      await db.exec(
        `INSERT INTO chunks (cacheKey, path, idx, startLine, endLine, content)
         SELECT 'bulk', '/ws/bulk.ts', 0, 0, 1, printf('%.*c', 4000, 'x')
         FROM (WITH RECURSIVE c(x) AS (SELECT 1 UNION ALL SELECT x+1 FROM c WHERE x < 200) SELECT x FROM c)`,
      );
      await db.run("DELETE FROM chunks WHERE cacheKey = 'bulk'");

      const report = await runIndexMaintenance({
        indexDir,
        now: NOW,
        activeTags: [{ directory: "/ws", branch: "main" }],
        db,
        lastVacuumAt: NOW - 8 * DAY,
      });

      expect(report.removedStaleTagPairs).toBe(1);
      expect(report.vacuumed).toBe(true);
      const remainingChunks = await db.all("SELECT id FROM chunks");
      expect(remainingChunks.map((r) => r.id)).toEqual([activeChunk]);
      const remainingFts = await db.all("SELECT chunkId FROM fts_metadata");
      expect(remainingFts.map((r) => r.chunkId)).toEqual([activeChunk]);
      const catalog = await db.all("SELECT dir FROM tag_catalog");
      expect(catalog.map((r) => r.dir)).toEqual(["/ws"]);
      const globalCache = await db.all("SELECT cacheKey FROM global_cache");
      expect(globalCache).toEqual([]);
      const freelist = await db.get("PRAGMA freelist_count");
      expect(freelist.freelist_count).toBe(0);
    } finally {
      await db.close();
    }
  });

  it("maybeRun gates on the weekly marker and only prepares when due", async () => {
    makeTable("stale", 10, NOW - STALE_INDEX_TTL_MS - DAY);
    let prepareCalls = 0;
    const prepare = async () => {
      prepareCalls++;
      return {};
    };

    const first = await maybeRunIndexMaintenance(indexDir, prepare, NOW);
    expect(first?.removedTables).toEqual(["stale"]);
    expect(prepareCalls).toBe(1);

    const second = await maybeRunIndexMaintenance(indexDir, prepare, NOW + DAY);
    expect(second).toBeNull();
    expect(prepareCalls).toBe(1);

    const third = await maybeRunIndexMaintenance(
      indexDir,
      prepare,
      NOW + 8 * DAY,
    );
    expect(third).not.toBeNull();
    expect(prepareCalls).toBe(2);
  });

  it("force bypasses the weekly gate to reclaim space for an over-cap index", async () => {
    makeTable("stale", 10, NOW - STALE_INDEX_TTL_MS - DAY);
    let prepareCalls = 0;
    const prepare = async () => {
      prepareCalls++;
      return {};
    };

    await maybeRunIndexMaintenance(indexDir, prepare, NOW);
    expect(prepareCalls).toBe(1);

    const forced = await maybeRunIndexMaintenance(
      indexDir,
      prepare,
      NOW + DAY,
      undefined,
      true,
    );
    expect(forced).not.toBeNull();
    expect(prepareCalls).toBe(2);
  });

  it("reads the hard cap from TNT_INDEX_MAX_BYTES and measures the directory", async () => {
    expect(resolveIndexMaxBytes({} as NodeJS.ProcessEnv)).toBe(MAX_INDEX_BYTES);
    expect(
      resolveIndexMaxBytes({
        TNT_INDEX_MAX_BYTES: "12345",
      } as NodeJS.ProcessEnv),
    ).toBe(12345);
    expect(
      resolveIndexMaxBytes({
        TNT_INDEX_MAX_BYTES: "nope",
      } as NodeJS.ProcessEnv),
    ).toBe(MAX_INDEX_BYTES);

    expect(await measureIndexDirBytes(path.join(indexDir, "missing"))).toBe(0);
    fs.writeFileSync(path.join(indexDir, "blob"), Buffer.alloc(100));
    expect(await measureIndexDirBytes(indexDir)).toBe(100);
  });

  it("reads the unused-project TTL from TNT_INDEX_TTL_DAYS", async () => {
    expect(resolveIndexTtlMs({} as NodeJS.ProcessEnv)).toBe(STALE_INDEX_TTL_MS);
    expect(
      resolveIndexTtlMs({ TNT_INDEX_TTL_DAYS: "7" } as NodeJS.ProcessEnv),
    ).toBe(7 * DAY);

    const previous = process.env.TNT_INDEX_TTL_DAYS;
    process.env.TNT_INDEX_TTL_DAYS = "1";
    try {
      const stale = makeTable("abandoned-project", 100, NOW - 2 * DAY);
      const recent = makeTable("recent-project", 100, NOW - 1 * DAY);
      const report = await runIndexMaintenance({ indexDir, now: NOW });
      expect(report.removedTables).toEqual(["abandoned-project"]);
      expect(fs.existsSync(stale)).toBe(false);
      expect(fs.existsSync(recent)).toBe(true);
    } finally {
      if (previous === undefined) {
        delete process.env.TNT_INDEX_TTL_DAYS;
      } else {
        process.env.TNT_INDEX_TTL_DAYS = previous;
      }
    }
  });

  it("never deletes session history when cleaning up index data", async () => {
    const sessionsDir = `${indexDir}-sessions`;
    fs.mkdirSync(sessionsDir, { recursive: true });
    const sessionFile = path.join(sessionsDir, "session-1.json");
    fs.writeFileSync(sessionFile, "{}");
    makeTable("abandoned-project", 100, NOW - 90 * DAY);

    await runIndexMaintenance({
      indexDir,
      now: NOW,
      ttlMs: 0,
      maxBytes: 1,
    });

    expect(fs.readFileSync(sessionFile, "utf8")).toBe("{}");
    fs.rmSync(sessionsDir, { recursive: true, force: true });
  });
});
