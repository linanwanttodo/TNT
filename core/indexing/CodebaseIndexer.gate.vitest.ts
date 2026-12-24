import * as fs from "node:fs";
import * as path from "node:path";

import { describe, expect, it, vi } from "vitest";

import { testConfigHandler, testIde } from "../test/fixtures";
import {
  addToTestDir,
  setUpTestDir,
  tearDownTestDir,
  TEST_DIR,
} from "../test/testDir";
import { getIndexSqlitePath } from "../util/paths";

import { CodebaseIndexer } from "./CodebaseIndexer";
import { IndexLock } from "./refreshIndex";
import { TestCodebaseIndex } from "./TestCodebaseIndex";

describe("CodebaseIndexer no-provider gate", () => {
  function makeIndexer() {
    const messenger = {
      send: vi.fn(),
      request: vi.fn(async () => {}),
      invoke: vi.fn(),
      on: vi.fn(),
      onError: vi.fn(),
    };
    const indexer = new CodebaseIndexer(
      testConfigHandler,
      testIde,
      messenger as any,
      false,
    );
    // Maintenance has its own tests; keep it out of the gate assertions.
    vi.spyOn(indexer as any, "runIndexMaintenanceIfDue").mockResolvedValue(
      undefined,
    );
    return { indexer, messenger };
  }

  it("skips walk and IndexLock when no provider asks for indexing", async () => {
    const { indexer, messenger } = makeIndexer();
    await indexer.initPromise;
    vi.spyOn(indexer as any, "getIndexesToBuild").mockResolvedValue([]);
    const refreshDirs = vi.spyOn(indexer as any, "refreshDirs");
    const lock = vi.spyOn(IndexLock, "lock");

    await indexer.refreshCodebaseIndex([TEST_DIR]);

    expect(lock).not.toHaveBeenCalled();
    expect(refreshDirs).not.toHaveBeenCalled();
    expect(messenger.request).toHaveBeenCalledWith(
      "indexProgress",
      expect.objectContaining({
        status: "done",
        desc: "No indexing provider configured",
      }),
    );
    lock.mockRestore();
  });

  it("still locks and refreshes when an index would be built", async () => {
    const { indexer } = makeIndexer();
    await indexer.initPromise;
    vi.spyOn(indexer as any, "getIndexesToBuild").mockResolvedValue([
      new TestCodebaseIndex(),
    ]);
    vi.spyOn(indexer as any, "refreshDirs").mockImplementation(
      async function* () {
        yield { status: "done", progress: 1, desc: "Completed" };
      },
    );
    const lock = vi.spyOn(IndexLock, "lock");

    await indexer.refreshCodebaseIndex([TEST_DIR]);

    expect(lock).toHaveBeenCalledTimes(1);
    lock.mockRestore();
  });

  it("skips single-file refresh when no provider asks for indexing", async () => {
    const { indexer } = makeIndexer();
    await indexer.initPromise;
    vi.spyOn(indexer as any, "getIndexesToBuild").mockResolvedValue([]);
    const refreshFiles = vi.spyOn(indexer as any, "refreshFiles");

    await indexer.refreshCodebaseIndexFiles(["/test/file.ts"]);

    expect(refreshFiles).not.toHaveBeenCalled();
  });

  it("degrades to skipping the build when the index storage cap is exceeded", async () => {
    const previousCap = process.env.TNT_INDEX_MAX_BYTES;
    process.env.TNT_INDEX_MAX_BYTES = "10";
    const indexDir = path.dirname(getIndexSqlitePath());
    const bigFile = path.join(indexDir, "oversized.bin");
    fs.mkdirSync(indexDir, { recursive: true });
    fs.writeFileSync(bigFile, Buffer.alloc(64));
    try {
      const { indexer, messenger } = makeIndexer();
      await indexer.initPromise;
      vi.spyOn(indexer as any, "getIndexesToBuild").mockResolvedValue([
        new TestCodebaseIndex(),
      ]);
      const refreshDirs = vi.spyOn(indexer as any, "refreshDirs");
      const lock = vi.spyOn(IndexLock, "lock");

      await indexer.refreshCodebaseIndex([TEST_DIR]);

      expect(refreshDirs).not.toHaveBeenCalled();
      expect(lock).not.toHaveBeenCalled();
      expect(messenger.request).toHaveBeenCalledWith(
        "indexProgress",
        expect.objectContaining({
          status: "failed",
          desc: expect.stringContaining("storage limit"),
        }),
      );
      lock.mockRestore();
    } finally {
      fs.rmSync(bigFile, { force: true });
      if (previousCap === undefined) {
        delete process.env.TNT_INDEX_MAX_BYTES;
      } else {
        process.env.TNT_INDEX_MAX_BYTES = previousCap;
      }
    }
  });

  it("skips a single-file refresh when the index storage cap is exceeded", async () => {
    const previousCap = process.env.TNT_INDEX_MAX_BYTES;
    process.env.TNT_INDEX_MAX_BYTES = "10";
    const indexDir = path.dirname(getIndexSqlitePath());
    const bigFile = path.join(indexDir, "oversized.bin");
    fs.mkdirSync(indexDir, { recursive: true });
    fs.writeFileSync(bigFile, Buffer.alloc(64));
    try {
      const { indexer } = makeIndexer();
      await indexer.initPromise;
      const getIndexes = vi.spyOn(indexer as any, "getIndexesToBuild");

      await indexer.refreshFile(`${TEST_DIR}/file.ts`, [TEST_DIR]);

      expect(getIndexes).not.toHaveBeenCalled();
    } finally {
      fs.rmSync(bigFile, { force: true });
      if (previousCap === undefined) {
        delete process.env.TNT_INDEX_MAX_BYTES;
      } else {
        process.env.TNT_INDEX_MAX_BYTES = previousCap;
      }
    }
  });

  it("stops an automatic build when the workspace has too many files", async () => {
    setUpTestDir();
    addToTestDir([
      ["a.ts", "export const a = 1;\n"],
      ["b.ts", "export const b = 2;\n"],
    ]);
    try {
      const { indexer, messenger } = makeIndexer();
      await indexer.initPromise;
      vi.spyOn(indexer as any, "getIndexesToBuild").mockResolvedValue([
        new TestCodebaseIndex(),
      ]);
      const indexFiles = vi.spyOn(indexer as any, "indexFiles");

      await indexer.refreshCodebaseIndex([TEST_DIR], { maxFiles: 1 });

      expect(indexFiles).not.toHaveBeenCalled();
      expect(messenger.request).toHaveBeenCalledWith(
        "indexProgress",
        expect.objectContaining({
          status: "failed",
          desc: expect.stringContaining("Too many files"),
        }),
      );
    } finally {
      tearDownTestDir();
    }
  });
});
