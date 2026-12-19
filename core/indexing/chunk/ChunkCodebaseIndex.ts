import * as path from "path";

import { Chunk, IndexTag, IndexingProgressUpdate } from "../../index.js";
import {
  DatabaseConnection,
  runInTransaction,
  SqliteDb,
} from "../refreshIndex.js";
import {
  IndexResultType,
  MarkCompleteCallback,
  PathAndCacheKey,
  RefreshIndexResults,
  type CodebaseIndex,
} from "../types.js";

import { getUriPathBasename } from "../../util/uri.js";
import { tagToString } from "../utils.js";
import { chunkDocument, shouldChunk } from "./chunk.js";

export class ChunkCodebaseIndex implements CodebaseIndex {
  relativeExpectedTime: number = 1;
  static artifactId = "chunks";
  artifactId: string = ChunkCodebaseIndex.artifactId;

  constructor(
    private readonly readFile: (filepath: string) => Promise<string>,
    private readonly maxChunkSize: number,
  ) {}

  async *update(
    tag: IndexTag,
    results: RefreshIndexResults,
    markComplete: MarkCompleteCallback,
    repoName: string | undefined,
  ): AsyncGenerator<IndexingProgressUpdate, any, unknown> {
    const db = await SqliteDb.get();
    await this.createTables(db);
    const tagString = tagToString(tag);

    let accumulatedProgress = 0;

    if (results.compute.length > 0) {
      const filepath = results.compute[0].path;
      const folderName = path.basename(path.dirname(filepath));

      yield {
        desc: `Chunking files in ${folderName}`,
        status: "indexing",
        progress: accumulatedProgress,
      };
      const chunks = await this.computeChunks(results.compute);
      await runInTransaction(db, async () => {
        await this.insertChunks(db, tagString, chunks);
        await markComplete(results.compute, IndexResultType.Compute);
      });
    }

    // Add tag
    for (const item of results.addTag) {
      await runInTransaction(db, async () => {
        try {
          await db.run(
            `
            INSERT INTO chunk_tags (chunkId, tag)
            SELECT id, ? FROM chunks
            WHERE cacheKey = ?
          `,
            [tagString, item.cacheKey],
          );
        } catch (e: any) {
          if (!e.message.includes("UNIQUE constraint")) {
            // Throw any errors other than duplicate tag
            // Possible the changes were already added by another instance of the extension
            // For example vscode running side by side with intellij
            throw e;
          }
        }
        await markComplete([item], IndexResultType.AddTag);
      });
      accumulatedProgress += 1 / results.addTag.length / 4;
      yield {
        progress: accumulatedProgress,
        desc: `Adding ${getUriPathBasename(item.path)}`,
        status: "indexing",
      };
    }

    // Remove tag
    for (const item of results.removeTag) {
      await runInTransaction(db, async () => {
        await db.run(
          `
          DELETE FROM chunk_tags
          WHERE tag = ?
            AND chunkId IN (
              SELECT id FROM chunks
              WHERE cacheKey = ? AND path = ?
            )
        `,
          [tagString, item.cacheKey, item.path],
        );
        await markComplete([item], IndexResultType.RemoveTag);
      });
      accumulatedProgress += 1 / results.removeTag.length / 4;
      yield {
        progress: accumulatedProgress,
        desc: `Removing ${getUriPathBasename(item.path)}`,
        status: "indexing",
      };
    }

    // Delete: every chunk row for this file version, not just the first.
    // The old code fetched one row by cacheKey and deleted only it, so the
    // remaining chunks of a multi-chunk file (and their tags/FTS rows)
    // became orphans that accumulated forever. Scoped by path as well as
    // cacheKey, matching the FTS/snippet/Lance deletes, so identical
    // content at another path keeps its chunks.
    for (const item of results.del) {
      await runInTransaction(db, async () => {
        const chunksToDelete = await db.all(
          "SELECT id FROM chunks WHERE cacheKey = ? AND path = ?",
          [item.cacheKey, item.path],
        );

        if (chunksToDelete.length > 0) {
          const ids = chunksToDelete.map((row) => row.id);
          const placeholders = ids.map(() => "?").join(",");
          await db.run(
            `DELETE FROM chunk_tags WHERE chunkId IN (${placeholders})`,
            ids,
          );
          // FTS rows for these chunks, when the FTS tables exist. The FTS
          // index's own delete pass then finds nothing and no-ops; cleaning
          // here also covers an FTS table left behind by a config that no
          // longer builds that index.
          if (await this.tableExists(db, "fts_metadata")) {
            if (await this.tableExists(db, "fts")) {
              await db.run(
                `DELETE FROM fts WHERE rowid IN (
                   SELECT id FROM fts_metadata
                   WHERE chunkId IN (${placeholders})
                 )`,
                ids,
              );
            }
            await db.run(
              `DELETE FROM fts_metadata WHERE chunkId IN (${placeholders})`,
              ids,
            );
          }
          await db.run(`DELETE FROM chunks WHERE id IN (${placeholders})`, ids);
        } else {
          console.debug(
            "Chunks to delete weren't found in the table: ",
            item.path,
          );
        }

        await markComplete([item], IndexResultType.Delete);
      });
      accumulatedProgress += 1 / results.del.length / 4;
      yield {
        progress: accumulatedProgress,
        desc: `Removing ${getUriPathBasename(item.path)}`,
        status: "indexing",
      };
    }
  }

  private async createTables(db: DatabaseConnection) {
    await db.exec(`CREATE TABLE IF NOT EXISTS chunks (
      id INTEGER PRIMARY KEY AUTOINCREMENT,
      cacheKey TEXT NOT NULL,
      path TEXT NOT NULL,
      idx INTEGER NOT NULL,
      startLine INTEGER NOT NULL,
      endLine INTEGER NOT NULL,
      content TEXT NOT NULL
    )`);

    await db.exec(`CREATE TABLE IF NOT EXISTS chunk_tags (
        id INTEGER PRIMARY KEY AUTOINCREMENT,
        tag TEXT NOT NULL,
        chunkId INTEGER NOT NULL,
        FOREIGN KEY (chunkId) REFERENCES chunks (id),
        UNIQUE (tag, chunkId)
    )`);
  }

  private async packToChunks(pack: PathAndCacheKey): Promise<Chunk[]> {
    const contents = await this.readFile(pack.path);
    if (!shouldChunk(pack.path, contents)) {
      return [];
    }
    const chunks: Chunk[] = [];
    const chunkParams = {
      filepath: pack.path,
      contents,
      maxChunkSize: this.maxChunkSize,
      digest: pack.cacheKey,
    };
    for await (const c of chunkDocument(chunkParams)) {
      chunks.push(c);
    }
    return chunks;
  }

  private async computeChunks(paths: PathAndCacheKey[]): Promise<Chunk[]> {
    const chunkLists = await Promise.all(
      paths.map((p) => this.packToChunks(p)),
    );
    return chunkLists.flat();
  }

  private async tableExists(
    db: DatabaseConnection,
    table: string,
  ): Promise<boolean> {
    const row = await db.get(
      "SELECT name FROM sqlite_master WHERE type IN ('table', 'view') AND name = ?",
      [table],
    );
    return !!row;
  }

  private async insertChunks(
    db: DatabaseConnection,
    tagString: string,
    chunks: Chunk[],
  ) {
    await runInTransaction(db, async () => {
      for (const c of chunks) {
        const { lastID } = await db.run(
          "INSERT INTO chunks (cacheKey, path, idx, startLine, endLine, content) VALUES (?, ?, ?, ?, ?, ?)",
          [c.digest, c.filepath, c.index, c.startLine, c.endLine, c.content],
        );
        await db.run("INSERT INTO chunk_tags (chunkId, tag) VALUES (?, ?)", [
          lastID,
          tagString,
        ]);
      }
    });
  }
}
