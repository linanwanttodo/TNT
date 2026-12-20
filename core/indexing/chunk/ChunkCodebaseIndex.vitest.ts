import { beforeAll, describe, expect, it, vi } from "vitest";

import { testIde } from "../../test/fixtures";
import {
  mockFileContents,
  mockFilename,
  mockPathAndCacheKey,
  updateIndexAndAwaitGenerator,
} from "../test/indexing";
import { addToTestDir } from "../../test/testDir";
import { DatabaseConnection, SqliteDb } from "../refreshIndex";
import { IndexResultType } from "../types";

import { ChunkCodebaseIndex } from "./ChunkCodebaseIndex";

vi.useFakeTimers();

describe("ChunkCodebaseIndex", () => {
  let index: ChunkCodebaseIndex;
  let db: DatabaseConnection;

  async function getAllChunks() {
    return await db.all("SELECT * FROM chunks");
  }

  async function getAllChunkTags() {
    return await db.all("SELECT * FROM chunk_tags");
  }

  beforeAll(async () => {
    index = new ChunkCodebaseIndex(testIde.readFile.bind(testIde), 1000);

    addToTestDir([[mockFilename, mockFileContents]]);

    db = await SqliteDb.get();
  });

  it.skip("should update the index and maintain expected database state, following the same processing order of results as the update method", async () => {
    const mockMarkComplete = vi
      .fn()
      .mockImplementation(() => Promise.resolve()) as any;

    // Compute test
    await updateIndexAndAwaitGenerator(index, "compute", mockMarkComplete);
    expect((await getAllChunks()).length).toBe(1);
    expect((await getAllChunkTags()).length).toBe(1);
    expect(mockMarkComplete).toHaveBeenCalledWith(
      [mockPathAndCacheKey],
      IndexResultType.Compute,
    );

    // RemoveTag test
    await updateIndexAndAwaitGenerator(index, "removeTag", mockMarkComplete);
    expect((await getAllChunkTags()).length).toBe(0);
    expect(mockMarkComplete).toHaveBeenCalledWith(
      [mockPathAndCacheKey],
      IndexResultType.RemoveTag,
    );

    // AddTag test
    await updateIndexAndAwaitGenerator(index, "addTag", mockMarkComplete);
    expect((await getAllChunkTags()).length).toBe(1);
    expect(mockMarkComplete).toHaveBeenCalledWith(
      [mockPathAndCacheKey],
      IndexResultType.AddTag,
    );

    // Delete test
    await updateIndexAndAwaitGenerator(index, "del", mockMarkComplete);
    expect((await getAllChunks()).length).toBe(0);
    expect((await getAllChunkTags()).length).toBe(0);
    expect(mockMarkComplete).toHaveBeenCalledWith(
      [mockPathAndCacheKey],
      IndexResultType.Delete,
    );
  });
});

describe("ChunkCodebaseIndex delete", () => {
  it("deletes every chunk row for the file version, its tags and FTS rows", async () => {
    const index = new ChunkCodebaseIndex(async () => "", 1000);
    const db = await SqliteDb.get();
    const tag = {
      directory: "/ws-delete-test",
      branch: "main",
      artifactId: ChunkCodebaseIndex.artifactId,
    };
    const empty = { compute: [], del: [], addTag: [], removeTag: [] };
    // Creates chunks/chunk_tags tables.
    for await (const _ of index.update(tag, empty, async () => {}, undefined)) {
    }
    await db.exec(
      `CREATE VIRTUAL TABLE IF NOT EXISTS fts USING fts5(path, content, tokenize='trigram')`,
    );
    await db.exec(`CREATE TABLE IF NOT EXISTS fts_metadata (
      id INTEGER PRIMARY KEY, path TEXT, cacheKey TEXT, chunkId INTEGER)`);

    const pathA = "file:///ws-delete-test/a.ts";
    const pathB = "file:///ws-delete-test/b.ts";
    const cacheKey = "delete-test-cache-key";
    const insertChunk = async (path: string, idx: number) => {
      const { lastID } = await db.run(
        "INSERT INTO chunks (cacheKey, path, idx, startLine, endLine, content) VALUES (?, ?, ?, 0, 1, ?)",
        [cacheKey, path, idx, `content ${idx} for ${path}`],
      );
      await db.run("INSERT INTO chunk_tags (chunkId, tag) VALUES (?, ?)", [
        lastID,
        "delete-test-tag",
      ]);
      const { lastID: ftsId } = await db.run(
        "INSERT INTO fts (path, content) VALUES (?, ?)",
        [path, `content ${idx} for ${path}`],
      );
      await db.run(
        "INSERT INTO fts_metadata (id, path, cacheKey, chunkId) VALUES (?, ?, ?, ?)",
        [ftsId, path, cacheKey, lastID],
      );
      return lastID!;
    };
    // Three chunks for a.ts (the old code deleted only the first), plus an
    // identical-content chunk at b.ts that must survive.
    await insertChunk(pathA, 0);
    await insertChunk(pathA, 1);
    await insertChunk(pathA, 2);
    const survivor = await insertChunk(pathB, 0);

    const markComplete = vi.fn(async () => {});
    for await (const _ of index.update(
      tag,
      { ...empty, del: [{ path: pathA, cacheKey }] },
      markComplete as any,
      undefined,
    )) {
    }

    const remaining = await db.all(
      "SELECT id, path FROM chunks WHERE cacheKey = ?",
      [cacheKey],
    );
    expect(remaining).toEqual([{ id: survivor, path: pathB }]);
    const tags = await db.all(
      "SELECT chunkId FROM chunk_tags WHERE tag = 'delete-test-tag'",
    );
    expect(tags.map((t) => t.chunkId)).toEqual([survivor]);
    const ftsMeta = await db.all(
      "SELECT chunkId FROM fts_metadata WHERE cacheKey = ?",
      [cacheKey],
    );
    expect(ftsMeta.map((t) => t.chunkId)).toEqual([survivor]);
    expect(markComplete).toHaveBeenCalledWith(
      [{ path: pathA, cacheKey }],
      IndexResultType.Delete,
    );

    // Clean up the survivor so shared-database tests see no leftovers.
    await db.run("DELETE FROM chunk_tags WHERE chunkId = ?", [survivor]);
    await db.run("DELETE FROM fts_metadata WHERE chunkId = ?", [survivor]);
    await db.run("DELETE FROM chunks WHERE id = ?", [survivor]);
  });
});
