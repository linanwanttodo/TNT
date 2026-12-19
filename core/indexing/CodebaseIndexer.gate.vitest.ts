import { describe, expect, it, vi } from "vitest";

import { testConfigHandler, testIde } from "../test/fixtures";
import { TEST_DIR } from "../test/testDir";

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
});
