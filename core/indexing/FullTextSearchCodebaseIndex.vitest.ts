import { beforeEach, describe, expect, it, test, vi } from "vitest";

import {
  insertMockChunks,
  mockPathAndCacheKey,
  updateIndexAndAwaitGenerator,
} from "./test/indexing";

import { FullTextSearchCodebaseIndex } from "./FullTextSearchCodebaseIndex";
import { DatabaseConnection, SqliteDb } from "./refreshIndex";
import { IndexResultType } from "./types";

describe.skip("FullTextSearchCodebaseIndex", () => {
  let index: FullTextSearchCodebaseIndex;
  let db: DatabaseConnection;

  async function getFts() {
    return await db.all("SELECT * FROM fts");
  }

  async function getFtsMetadata() {
    return await db.all("SELECT * FROM fts_metadata");
  }

  beforeEach(async () => {
    db = await SqliteDb.get();
    index = new FullTextSearchCodebaseIndex();
  });

  it("should update the index and maintain expected database state", async () => {
    const mockMarkComplete = vi
      .fn()
      .mockImplementation(() => Promise.resolve()) as any;

    await insertMockChunks();

    // Compute test
    await updateIndexAndAwaitGenerator(index, "compute", mockMarkComplete);
    expect((await getFts()).length).toBe(1);
    expect((await getFtsMetadata()).length).toBe(1);
    expect(mockMarkComplete).toHaveBeenCalledWith(
      [mockPathAndCacheKey],
      IndexResultType.Compute,
    );

    // RemoveTag test - currently, we don't do anything other than mark complete
    await updateIndexAndAwaitGenerator(index, "removeTag", mockMarkComplete);
    expect(mockMarkComplete).toHaveBeenCalledWith(
      [mockPathAndCacheKey],
      IndexResultType.RemoveTag,
    );

    // AddTag test - currently, we don't do anything other than mark complete
    await updateIndexAndAwaitGenerator(index, "addTag", mockMarkComplete);
    expect(mockMarkComplete).toHaveBeenCalledWith(
      [mockPathAndCacheKey],
      IndexResultType.AddTag,
    );

    // Delete test
    await updateIndexAndAwaitGenerator(index, "del", mockMarkComplete);
    expect((await getFts()).length).toBe(0);
    expect((await getFtsMetadata()).length).toBe(0);
    expect(mockMarkComplete).toHaveBeenCalledWith(
      [mockPathAndCacheKey],
      IndexResultType.Delete,
    );
  });
});

describe("FullTextSearchCodebaseIndex compute/delete", () => {
  it("inserts FTS rows for all chunks of a file and deletes them all", async () => {
    const db = await SqliteDb.get();
    const index = new FullTextSearchCodebaseIndex();
    const tag = {
      directory: "/ws-fts-test",
      branch: "main",
      artifactId: FullTextSearchCodebaseIndex.artifactId,
    };
    const item = { path: "file:///ws-fts-test/a.ts", cacheKey: "fts-test-key" };
    const empty = { compute: [], del: [], addTag: [], removeTag: [] };
    // Creates fts/fts_metadata; chunks table may already exist from other
    // suites, create it the same way ChunkCodebaseIndex does if not.
    for await (const _ of index.update(tag, empty, async () => {}, undefined)) {
    }
    await db.exec(`CREATE TABLE IF NOT EXISTS chunks (
      id INTEGER PRIMARY KEY AUTOINCREMENT, cacheKey TEXT NOT NULL,
      path TEXT NOT NULL, idx INTEGER NOT NULL, startLine INTEGER NOT NULL,
      endLine INTEGER NOT NULL, content TEXT NOT NULL)`);
    for (let i = 0; i < 3; i++) {
      await db.run(
        "INSERT INTO chunks (cacheKey, path, idx, startLine, endLine, content) VALUES (?, ?, ?, 0, 1, ?)",
        [item.cacheKey, item.path, i, `fts chunk content ${i}`],
      );
    }

    const markComplete = vi.fn(async () => {});
    for await (const _ of index.update(
      tag,
      { ...empty, compute: [item] },
      markComplete as any,
      undefined,
    )) {
    }
    const meta = await db.all("SELECT * FROM fts_metadata WHERE cacheKey = ?", [
      item.cacheKey,
    ]);
    expect(meta).toHaveLength(3);
    expect(markComplete).toHaveBeenCalledWith([item], IndexResultType.Compute);

    for await (const _ of index.update(
      tag,
      { ...empty, del: [item] },
      markComplete as any,
      undefined,
    )) {
    }
    expect(
      await db.all("SELECT * FROM fts_metadata WHERE cacheKey = ?", [
        item.cacheKey,
      ]),
    ).toHaveLength(0);
    expect(
      await db.all("SELECT * FROM fts WHERE path = ?", [item.path]),
    ).toHaveLength(0);

    await db.run("DELETE FROM chunks WHERE cacheKey = ?", [item.cacheKey]);
  });
});
