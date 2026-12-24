import * as fs from "fs/promises";
import * as path from "path";

import { ConfigHandler } from "../config/ConfigHandler.js";
import {
  ContextIndexingType,
  TntConfig,
  IDE,
  IndexingProgressUpdate,
  IndexTag,
} from "../index.js";
import type { FromCoreProtocol, ToCoreProtocol } from "../protocol";
import type { IMessenger } from "../protocol/messenger";
import { extractMinimalStackTraceInfo } from "../util/extractMinimalStackTraceInfo.js";
import { Logger } from "../util/Logger.js";
import { getIndexSqlitePath, getLanceDbPath } from "../util/paths.js";
import { findUriInDirs, getUriPathBasename } from "../util/uri.js";

import { ConfigResult } from "@tnt/config-yaml";
import { LLMError } from "../llm/index.js";
import { getRootCause } from "../util/errors.js";
import { ChunkCodebaseIndex } from "./chunk/ChunkCodebaseIndex.js";
import { CodeSnippetsCodebaseIndex } from "./CodeSnippetsIndex.js";
import { embedModelsAreEqual } from "./embedModels.js";
import { FullTextSearchCodebaseIndex } from "./FullTextSearchCodebaseIndex.js";
import { LanceDbIndex } from "./LanceDbIndex.js";
import {
  formatIndexBytes,
  maybeRunIndexMaintenance,
  measureIndexDirBytes,
  resolveIndexMaxBytes,
} from "./indexMaintenance.js";
import {
  getComputeDeleteAddRemove,
  IndexLock,
  SqliteDb,
} from "./refreshIndex.js";
import { lanceTableNameForTag } from "./utils.js";
import {
  CodebaseIndex,
  IndexResultType,
  PathAndCacheKey,
  RefreshIndexResults,
} from "./types.js";
import { walkDirAsync } from "./walkDir.js";

export class PauseToken {
  constructor(private _paused: boolean) {}

  set paused(value: boolean) {
    this._paused = value;
  }

  get paused(): boolean {
    return this._paused;
  }
}

/** Chunk size used for full-text search when no embeddings model is configured. */
const DEFAULT_MAX_EMBEDDING_CHUNK_SIZE = 500;

const INDEX_BUDGET_CHECK_INTERVAL_MS = 2_000;

interface IndexBudgetStatus {
  over: boolean;
  totalBytes: number;
  maxBytes: number;
  checkedAt: number;
}

export class CodebaseIndexer {
  /**
   * We batch for two reasons:
   * - To limit memory usage for indexes that perform computations locally, e.g. FTS
   * - To make as few requests as possible to the embeddings providers
   */
  filesPerBatch = 200;
  // We normally allow this to run in the background,
  // and only need to `await` it for tests.
  public initPromise: Promise<void>;
  private config!: TntConfig;
  private indexingCancellationController: AbortController;
  private codebaseIndexingState: IndexingProgressUpdate;
  private readonly pauseToken: PauseToken;
  private builtIndexes: CodebaseIndex[] = [];

  private getUserFriendlyIndexName(artifactId: string): string {
    if (artifactId === FullTextSearchCodebaseIndex.artifactId)
      return "Full text search";
    if (artifactId === CodeSnippetsCodebaseIndex.artifactId)
      return "Code snippets";
    if (artifactId === ChunkCodebaseIndex.artifactId) return "Chunking";
    if (artifactId.startsWith("vectordb")) return "Embedding";
    return artifactId; // fallback to original
  }

  // Note that we exclude certain Sqlite errors that we do not want to clear the indexes on,
  // e.g. a `SQLITE_BUSY` error.
  errorsRegexesToClearIndexesOn = [
    /Invalid argument error: Values length (d+) is less than the length ((d+)) multiplied by the value size (d+)/,
    /SQLITE_CONSTRAINT/,
    /SQLITE_ERROR/,
    /SQLITE_CORRUPT/,
    /SQLITE_IOERR/,
    /SQLITE_FULL/,
  ];

  constructor(
    private readonly configHandler: ConfigHandler,
    protected readonly ide: IDE,
    private readonly messenger?: IMessenger<ToCoreProtocol, FromCoreProtocol>,
    initialPaused: boolean = false,
  ) {
    this.codebaseIndexingState = {
      status: "loading",
      desc: "loading",
      progress: 0,
    };

    // Initialize pause token
    this.pauseToken = new PauseToken(initialPaused);

    this.initPromise = this.init(configHandler);

    this.indexingCancellationController = new AbortController();
    this.indexingCancellationController.abort(); // initialize and abort so that a new one can be created
  }

  // Initialization - load config and attach config listener
  private async init(configHandler: ConfigHandler) {
    const result = await configHandler.loadConfig();
    await this.handleConfigUpdate(result);
    configHandler.onConfigUpdate(
      this.handleConfigUpdate.bind(this) as (arg: any) => void,
    );
  }

  set paused(value: boolean) {
    this.pauseToken.paused = value;
  }

  get paused(): boolean {
    return this.pauseToken.paused;
  }

  async clearIndexes() {
    const sqliteFilepath = getIndexSqlitePath();
    const lanceDbFolder = getLanceDbPath();

    try {
      await fs.unlink(sqliteFilepath);
    } catch (error) {
      Logger.error(error, {
        filepath: sqliteFilepath,
      });
      console.error(`Error deleting ${sqliteFilepath} folder: ${error}`);
    }

    try {
      await fs.rm(lanceDbFolder, { recursive: true, force: true });
    } catch (error) {
      Logger.error(error, {
        folderPath: lanceDbFolder,
      });
      console.error(`Error deleting ${lanceDbFolder}: ${error}`);
    }
  }

  protected async getIndexesToBuild(): Promise<CodebaseIndex[]> {
    const { config } = await this.configHandler.loadConfig();
    if (!config) {
      // Nothing is built and nothing is said, which reads downstream as "this
      // workspace has nothing to find". Both empty outcomes here are worth a
      // line: this one, and the one below for a config whose providers ask for
      // no indexing at all.
      Logger.debug("Not building indexes: no config loaded");
      return [];
    }

    const embeddingsModel = config.selectedModelByRole.embed;

    const indexTypesToBuild = new Set(
      // use set to remove duplicates
      config.contextProviders
        .map((provider) => provider.description.dependsOnIndexing)
        .filter((indexType) => Array.isArray(indexType)) // remove undefined indexTypes
        .flat(),
    );

    if (indexTypesToBuild.size === 0) {
      // The other silent empty: a config that loaded, holding no provider that
      // asks for an index. Names, because "which providers did this load see"
      // is the question every search that returns nothing raises.
      Logger.debug("No provider in the loaded config asks for indexing", {
        contextProviders: config.contextProviders.map(
          (provider) => provider.description.title,
        ),
      });
    }

    const indexTypeToIndexerMapping: Record<
      ContextIndexingType,
      () => Promise<CodebaseIndex | null>
    > = {
      // Chunking stores the chunks the other two indexes read, so it only
      // needs a chunk-size setting, not an embeddings model.
      chunk: async () =>
        new ChunkCodebaseIndex(
          this.ide.readFile.bind(this.ide),
          embeddingsModel?.maxEmbeddingChunkSize ??
            DEFAULT_MAX_EMBEDDING_CHUNK_SIZE,
        ),
      codeSnippets: async () => new CodeSnippetsCodebaseIndex(this.ide),
      fullTextSearch: async () => new FullTextSearchCodebaseIndex(),
      // Only this index needs the embeddings model, and only when the config
      // selects one: a provider that asks for full-text search alone still
      // gets its index built.
      embeddings: async () => {
        if (!embeddingsModel) {
          return null;
        }
        const lanceDbIndex = await LanceDbIndex.create(
          embeddingsModel,
          this.ide.readFile.bind(this.ide),
        );
        return lanceDbIndex;
      },
    };

    const indexes: CodebaseIndex[] = [];
    // Producers before consumers: full-text search and embeddings read the
    // chunk table, so chunking (and code snippets, which a provider may also
    // ask for) has to run in the same pass, not in the next one. The declared
    // provider order puts them first, which would leave the readers empty on
    // the first index of a workspace.
    const buildOrder: Record<ContextIndexingType, number> = {
      chunk: 0,
      codeSnippets: 1,
      fullTextSearch: 2,
      embeddings: 3,
    };
    const orderedIndexTypes = [...indexTypesToBuild].sort(
      (a, b) => buildOrder[a] - buildOrder[b],
    );
    // not parallelizing to avoid race conditions in sqlite
    for (const indexType of orderedIndexTypes) {
      if (indexType && indexType in indexTypeToIndexerMapping) {
        const index = await indexTypeToIndexerMapping[indexType]();
        if (index) {
          indexes.push(index);
        }
      }
    }

    this.builtIndexes = indexes;
    return indexes;
  }

  private totalIndexOps(results: RefreshIndexResults): number {
    return (
      results.compute.length +
      results.del.length +
      results.addTag.length +
      results.removeTag.length
    );
  }

  private singleFileIndexOps(
    results: RefreshIndexResults,
    lastUpdated: PathAndCacheKey[],
    filePath: string,
  ): [RefreshIndexResults, PathAndCacheKey[]] {
    const filterFn = (item: PathAndCacheKey) => item.path === filePath;
    const compute = results.compute.filter(filterFn);
    const del = results.del.filter(filterFn);
    const addTag = results.addTag.filter(filterFn);
    const removeTag = results.removeTag.filter(filterFn);
    const newResults = {
      compute,
      del,
      addTag,
      removeTag,
    };
    const newLastUpdated = lastUpdated.filter(filterFn);
    return [newResults, newLastUpdated];
  }

  public async refreshFile(
    file: string,
    workspaceDirs: string[],
  ): Promise<void> {
    if (this.pauseToken.paused) {
      // FIXME: by returning here, there is a chance that while paused a file is modified and
      // then after unpausing the file is not reindexed
      return;
    }
    if ((await this.checkIndexBudget()).over) {
      Logger.debug(
        "Skipping single-file index refresh: index storage limit reached",
      );
      return;
    }
    const { foundInDir } = findUriInDirs(file, workspaceDirs);
    if (!foundInDir) {
      return;
    }
    const branch = await this.ide.getBranch(foundInDir);
    const repoName = await this.ide.getRepoName(foundInDir);
    const indexesToBuild = await this.getIndexesToBuild();
    const stats = await this.ide.getFileStats([file]);
    const filePath = Object.keys(stats)[0];
    for (const index of indexesToBuild) {
      const tag = {
        directory: foundInDir,
        branch,
        artifactId: index.artifactId,
      };
      const [fullResults, fullLastUpdated, markComplete] =
        await getComputeDeleteAddRemove(
          tag,
          { ...stats },
          (filepath) => this.ide.readFile(filepath),
          repoName,
        );

      const [results, lastUpdated] = this.singleFileIndexOps(
        fullResults,
        fullLastUpdated,
        filePath,
      );
      // Don't update if nothing to update. Some of the indices might do unnecessary setup work
      if (this.totalIndexOps(results) + lastUpdated.length === 0) {
        continue;
      }

      for await (const _ of index.update(
        tag,
        results,
        markComplete,
        repoName,
      )) {
      }
    }
  }

  private async *refreshFiles(
    files: string[],
  ): AsyncGenerator<IndexingProgressUpdate> {
    let progress = 0;
    if (files.length === 0) {
      yield {
        progress: 1,
        desc: "Indexing Complete",
        status: "done",
      };
    }

    const workspaceDirs = await this.ide.getWorkspaceDirs();

    const progressPer = 1 / files.length;
    try {
      for (const file of files) {
        yield {
          progress,
          desc: `Indexing file ${file}...`,
          status: "indexing",
        };
        await this.refreshFile(file, workspaceDirs);

        progress += progressPer;

        if (this.pauseToken.paused) {
          yield* this.yieldUpdateAndPause();
        }
      }

      yield {
        progress: 1,
        desc: "Indexing Complete",
        status: "done",
      };
    } catch (err) {
      yield this.handleErrorAndGetProgressUpdate(err);
    }
  }

  async *refreshDirs(
    dirs: string[],
    abortSignal: AbortSignal,
    options: { maxFiles?: number } = {},
  ): AsyncGenerator<IndexingProgressUpdate> {
    let progress = 0;

    if (dirs.length === 0) {
      yield {
        progress: 1,
        desc: "Nothing to index",
        status: "done",
      };
      return;
    }

    const { config } = await this.configHandler.loadConfig();
    if (!config) {
      return;
    }
    if (config.disableIndexing) {
      yield {
        progress,
        desc: "Indexing is disabled",
        status: "disabled",
      };
      return;
    } else {
      yield {
        progress,
        desc: "Starting indexing",
        status: "loading",
      };
    }

    // Wait until Git Extension has loaded to report progress
    // so we don't appear stuck at 0% while waiting
    await this.ide.getRepoName(dirs[0]);

    yield {
      progress,
      desc: "Starting indexing...",
      status: "loading",
    };
    const beginTime = Date.now();
    let collectedWarnings: string[] = [];

    for (const directory of dirs) {
      const dirBasename = getUriPathBasename(directory);
      yield {
        progress,
        desc: `Discovering files in ${dirBasename}...`,
        status: "indexing",
      };
      const directoryFiles = [];
      for await (const p of walkDirAsync(directory, this.ide, {
        source: "codebase indexing: refresh dirs",
      })) {
        directoryFiles.push(p);
        if (options.maxFiles && directoryFiles.length > options.maxFiles) {
          yield {
            progress: 0,
            desc: `Too many files to index automatically (more than ${options.maxFiles}); run /index to build the index manually`,
            status: "failed",
          };
          return;
        }
        if (abortSignal.aborted) {
          // Everything collected so far is dropped without a word, so a build
          // cancelled here leaves a workspace that searches as empty. The count
          // is what distinguishes this from an index that was never asked for.
          Logger.debug("Codebase index walk cancelled mid-directory", {
            directory,
            filesDiscovered: directoryFiles.length,
          });
          yield {
            progress: 0,
            desc: "Indexing cancelled",
            status: "cancelled",
          };
          return;
        }
        if (this.pauseToken.paused) {
          yield* this.yieldUpdateAndPause();
        }
      }

      Logger.debug("Discovered files for the codebase index", {
        directory,
        filesDiscovered: directoryFiles.length,
      });

      const branch = await this.ide.getBranch(directory);
      const repoName = await this.ide.getRepoName(directory);
      let nextLogThreshold = 0;
      let lastBudgetCheckAt = 0;

      for await (const updateDesc of this.indexFiles(
        directory,
        directoryFiles,
        branch,
        repoName,
      )) {
        const now = Date.now();
        if (now - lastBudgetCheckAt >= INDEX_BUDGET_CHECK_INTERVAL_MS) {
          lastBudgetCheckAt = now;
          const budget = await this.measureIndexBudget();
          if (budget.over) {
            yield {
              progress: updateDesc.progress,
              desc: `Index storage limit reached (${formatIndexBytes(budget.totalBytes)} of ${formatIndexBytes(budget.maxBytes)}); indexing stopped`,
              status: "failed",
            };
            return;
          }
        }
        // Handle pausing in this loop because it's the only one really taking time
        if (abortSignal.aborted) {
          yield {
            progress: 0,
            desc: "Indexing cancelled",
            status: "cancelled",
          };
          return;
        }
        if (this.pauseToken.paused) {
          yield* this.yieldUpdateAndPause();
        }

        // Collect warnings from indexFiles
        if (updateDesc.warnings && updateDesc.warnings.length > 0) {
          collectedWarnings = [...updateDesc.warnings];
        }

        yield updateDesc;
        if (updateDesc.progress >= nextLogThreshold) {
          // log progress every 2.5%
          nextLogThreshold += 0.025;
          this.logProgress(
            beginTime,
            Math.floor(directoryFiles.length * updateDesc.progress),
            updateDesc.progress,
          );
        }
      }
    }

    // Final completion message with preserved warnings
    yield {
      progress: 1,
      desc:
        collectedWarnings.length > 0
          ? `Indexing completed with ${collectedWarnings.length} warning(s)`
          : "Indexing Complete",
      status: "done",
      warnings: collectedWarnings.length > 0 ? collectedWarnings : undefined,
    };
    this.logProgress(beginTime, 0, 1);
  }

  private handleErrorAndGetProgressUpdate(
    err: unknown,
  ): IndexingProgressUpdate {
    console.log("error when indexing: ", err);
    if (err instanceof Error) {
      const cause = getRootCause(err);
      if (cause instanceof LLMError) {
        throw cause;
      }
      return this.errorToProgressUpdate(err);
    }
    return {
      progress: 0,
      desc: `Indexing failed: ${err}`,
      status: "failed",
      debugInfo: extractMinimalStackTraceInfo((err as any)?.stack),
    };
  }

  private errorToProgressUpdate(err: Error): IndexingProgressUpdate {
    const cause = getRootCause(err);
    let errMsg: string = `${cause}`;
    let shouldClearIndexes = false;

    // Check if any of the error regexes match
    for (const regexStr of this.errorsRegexesToClearIndexesOn) {
      const regex = new RegExp(regexStr);
      const match = err.message.match(regex);

      if (match !== null) {
        shouldClearIndexes = true;
        break;
      }
    }

    return {
      progress: 0,
      desc: errMsg,
      status: "failed",
      shouldClearIndexes,
      debugInfo: extractMinimalStackTraceInfo(err.stack),
    };
  }

  private logProgress(
    beginTime: number,
    completedFileCount: number,
    progress: number,
  ) {
    const timeTaken = Date.now() - beginTime;
    const seconds = Math.round(timeTaken / 1000);
    const progressPercentage = (progress * 100).toFixed(1);
    const filesPerSec = (completedFileCount / seconds).toFixed(2);
    // console.debug(
    //   `Indexing: ${progressPercentage}% complete, elapsed time: ${seconds}s, ${filesPerSec} file/sec`,
    // );
  }

  private async *yieldUpdateAndPause(): AsyncGenerator<IndexingProgressUpdate> {
    yield {
      progress: 0,
      desc: "Indexing Paused",
      status: "paused",
    };
    while (this.pauseToken.paused) {
      await new Promise((resolve) => setTimeout(resolve, 100));
    }
  }

  /*
   * Enables the indexing operation to be completed in batches, this is important in large
   * repositories where indexing can quickly use up all the memory available
   */
  private *batchRefreshIndexResults(
    results: RefreshIndexResults,
  ): Generator<RefreshIndexResults> {
    let curPos = 0;
    while (
      curPos < results.compute.length ||
      curPos < results.del.length ||
      curPos < results.addTag.length ||
      curPos < results.removeTag.length
    ) {
      yield {
        compute: results.compute.slice(curPos, curPos + this.filesPerBatch),
        del: results.del.slice(curPos, curPos + this.filesPerBatch),
        addTag: results.addTag.slice(curPos, curPos + this.filesPerBatch),
        removeTag: results.removeTag.slice(curPos, curPos + this.filesPerBatch),
      };
      curPos += this.filesPerBatch;
    }
  }

  private async *indexFiles(
    directory: string,
    files: string[],
    branch: string,
    repoName: string | undefined,
  ): AsyncGenerator<IndexingProgressUpdate> {
    const stats = await this.ide.getFileStats(files);
    const indexesToBuild = await this.getIndexesToBuild();
    let completedIndexCount = 0;
    let progress = 0;
    const warnings: string[] = [];

    for (const codebaseIndex of indexesToBuild) {
      const tag: IndexTag = {
        directory,
        branch,
        artifactId: codebaseIndex.artifactId,
      };
      yield {
        progress: progress,
        desc: `Planning changes for ${codebaseIndex.artifactId} index...`,
        status: "indexing",
        warnings: warnings.length > 0 ? [...warnings] : undefined,
      };

      try {
        const [results, lastUpdated, markComplete] =
          await getComputeDeleteAddRemove(
            tag,
            { ...stats },
            (filepath) => this.ide.readFile(filepath),
            repoName,
          );
        const totalOps = this.totalIndexOps(results);
        let completedOps = 0;

        // Don't update if nothing to update. Some of the indices might do unnecessary setup work
        if (totalOps > 0) {
          for (const subResult of this.batchRefreshIndexResults(results)) {
            try {
              for await (const { desc } of codebaseIndex.update(
                tag,
                subResult,
                markComplete,
                repoName,
              )) {
                yield {
                  progress,
                  desc,
                  status: "indexing",
                  warnings: warnings.length > 0 ? [...warnings] : undefined,
                };
              }
              completedOps +=
                subResult.compute.length +
                subResult.del.length +
                subResult.addTag.length +
                subResult.removeTag.length;
              progress =
                (completedIndexCount + completedOps / totalOps) *
                (1 / indexesToBuild.length);
            } catch (err) {
              // Collect non-fatal errors as warnings and continue
              const warningMsg =
                err instanceof Error ? err.message : String(err);
              const friendlyName = this.getUserFriendlyIndexName(
                codebaseIndex.artifactId,
              );
              warnings.push(`${friendlyName}: ${warningMsg}`);
              console.warn(`${friendlyName}: ${warningMsg}`, err);

              // Complete this batch and continue with next
              completedOps +=
                subResult.compute.length +
                subResult.del.length +
                subResult.addTag.length +
                subResult.removeTag.length;
              progress =
                (completedIndexCount + completedOps / totalOps) *
                (1 / indexesToBuild.length);
            }
          }
        }

        await markComplete(lastUpdated, IndexResultType.UpdateLastUpdated);
        completedIndexCount += 1;
      } catch (err) {
        // Handle errors during planning phase
        const cause = getRootCause(err as Error);
        if (cause instanceof LLMError) {
          // LLM errors are critical, re-throw them
          throw cause;
        }

        // Collect planning errors as warnings and continue to next index
        const errorMsg = err instanceof Error ? err.message : String(err);
        const friendlyName = this.getUserFriendlyIndexName(
          codebaseIndex.artifactId,
        );
        warnings.push(`${friendlyName}: ${errorMsg}`);
        console.warn(
          `Warning during ${codebaseIndex.artifactId} planning:`,
          err,
        );
        completedIndexCount += 1;
        progress = completedIndexCount * (1 / indexesToBuild.length);
      }
    }

    // Final update with any collected warnings
    if (warnings.length > 0) {
      yield {
        progress: 1,
        desc: `Indexing completed with ${warnings.length} warning(s)`,
        status: "done",
        warnings: [...warnings],
      };
    }
  }

  // New methods using messenger directly

  private updateProgress(update: IndexingProgressUpdate) {
    this.codebaseIndexingState = update;
    if (this.messenger) {
      void this.messenger.request("indexProgress", update);
    }
  }

  private async sendIndexingErrorTelemetry(update: IndexingProgressUpdate) {
    console.debug(
      "Indexing failed with error: ",
      update.desc,
      update.debugInfo,
    );
  }

  /**
   * We want to prevent sqlite concurrent write errors
   * when there are 2 indexing happening from different windows.
   * We want the other window to wait until the first window's indexing finishes.
   * Incase the first window closes before indexing is finished,
   * we want to unlock the IndexLock by checking the last timestamp.
   */
  private async *waitForDBIndex(): AsyncGenerator<IndexingProgressUpdate> {
    let foundLock = await IndexLock.isLocked();
    while (foundLock?.locked) {
      if ((Date.now() - foundLock.timestamp) / 1000 > 10) {
        console.log(`${foundLock.dirs} is not being indexed... unlocking`);
        await IndexLock.unlock();
        break;
      }
      console.log(`indexing ${foundLock.dirs}`);
      yield {
        progress: 0,
        desc: "",
        status: "waiting",
      };
      await new Promise((resolve) => setTimeout(resolve, 1000));
      foundLock = await IndexLock.isLocked();
    }
  }

  public async wasAnyOneIndexAdded() {
    const indexes = await this.getIndexesToBuild();
    return !indexes.every((index) =>
      this.builtIndexes.some(
        (builtIndex) => builtIndex.artifactId === index.artifactId,
      ),
    );
  }

  /**
   * Weekly index disk governance (stale-table TTL, size cap, orphan sweep,
   * VACUUM). Fire-and-forget from the caller's perspective: a maintenance
   * failure must never fail indexing. The due-check inside
   * maybeRunIndexMaintenance runs before any of this preparation, so the
   * common path is one marker-file read.
   */
  protected async runIndexMaintenanceIfDue(
    paths: string[],
    indexes: CodebaseIndex[],
    force: boolean = false,
  ): Promise<void> {
    // dirname of the sqlite path, not getIndexFolderPath(): the latter
    // creates the directory, which a no-provider startup must not do.
    const indexDir = path.dirname(getIndexSqlitePath());
    try {
      await maybeRunIndexMaintenance(
        indexDir,
        async () => {
          const activeTags = [];
          const activeTableNames: string[] = [];
          for (const directory of paths) {
            const branch = await this.ide.getBranch(directory);
            activeTags.push({ directory, branch });
            for (const index of indexes) {
              if (index.artifactId.startsWith("vectordb")) {
                activeTableNames.push(
                  lanceTableNameForTag({
                    directory,
                    branch,
                    artifactId: index.artifactId,
                  }),
                );
              }
            }
          }
          const { config } = await this.configHandler.loadConfig();
          const embeddingId = config?.selectedModelByRole.embed?.embeddingId;
          if (embeddingId) {
            // Docs table for the current embedding model (DocsService naming).
            activeTableNames.push(
              `docs${embeddingId}`.replace(/[^a-zA-Z0-9_.-]/g, "_"),
            );
            // When the gate above skipped building indexes (no provider, or
            // indexing disabled) the vectordb table for the current model is
            // still this workspace's table; name it so maintenance spares it.
            for (const { directory, branch } of activeTags) {
              activeTableNames.push(
                lanceTableNameForTag({
                  directory,
                  branch,
                  artifactId: `vectordb::${embeddingId}`,
                }),
              );
            }
          }
          return {
            activeTags,
            activeTableNames,
            // Without an embedding model we cannot tell which docs table is
            // current, so spare them all rather than guess.
            protectedTablePrefixes: embeddingId ? [] : ["docs"],
            // Only open sqlite if it already exists; opening creates it.
            db: (await fs
              .stat(getIndexSqlitePath())
              .then(() => true)
              .catch(() => false))
              ? await SqliteDb.get()
              : null,
          };
        },
        Date.now(),
        undefined,
        force,
      );
    } catch (e) {
      Logger.debug("Index maintenance failed", { error: `${e}` });
    }
  }

  private budgetStatus: IndexBudgetStatus | null = null;

  private async measureIndexBudget(): Promise<IndexBudgetStatus> {
    const indexDir = path.dirname(getIndexSqlitePath());
    const maxBytes = resolveIndexMaxBytes();
    const totalBytes = await measureIndexDirBytes(indexDir);
    return {
      over: totalBytes > maxBytes,
      totalBytes,
      maxBytes,
      checkedAt: Date.now(),
    };
  }

  /**
   * Whether the index directory is over its hard cap, cached for a short
   * window so per-file writes do not walk the directory on every edit.
   */
  private async checkIndexBudget(
    force: boolean = false,
  ): Promise<IndexBudgetStatus> {
    if (
      !force &&
      this.budgetStatus &&
      Date.now() - this.budgetStatus.checkedAt < INDEX_BUDGET_CHECK_INTERVAL_MS
    ) {
      return this.budgetStatus;
    }
    this.budgetStatus = await this.measureIndexBudget();
    return this.budgetStatus;
  }

  public async refreshCodebaseIndex(
    paths: string[],
    options: { maxFiles?: number } = {},
  ) {
    if (!this.indexingCancellationController.signal.aborted) {
      this.indexingCancellationController.abort();
    }
    const localController = new AbortController();
    this.indexingCancellationController = localController;
    this.budgetStatus = null;

    // No provider asks for indexing (the default config): skip the walk
    // and the IndexLock entirely instead of creating an empty index.sqlite
    // and scanning the workspace on every startup. This mirrors the CLI
    // warmup gate. Maintenance still gets its weekly chance to reclaim
    // tables left behind by a since-removed provider.
    const { config } = await this.configHandler.loadConfig();
    // Checked before building indexes so a disabled config does not even
    // load the LanceDB native module.
    const indexesToBuild = config?.disableIndexing
      ? []
      : await this.getIndexesToBuild();
    if (indexesToBuild.length === 0 || config?.disableIndexing) {
      Logger.debug("Skipping codebase index refresh", {
        indexesToBuild: indexesToBuild.map((index) => index.artifactId),
        disableIndexing: !!config?.disableIndexing,
      });
      this.updateProgress({
        progress: 1,
        desc: config?.disableIndexing
          ? "Indexing is disabled"
          : "No indexing provider configured",
        status: config?.disableIndexing ? "disabled" : "done",
      });
      void this.runIndexMaintenanceIfDue(paths, indexesToBuild);
      if (this.indexingCancellationController === localController) {
        this.indexingCancellationController.abort();
      }
      return;
    }

    // Hard disk cap: when the index directory is already over budget, try
    // reclaiming stale tables immediately once, then degrade to skipping the
    // build instead of writing further past the cap.
    let budget = await this.measureIndexBudget();
    if (budget.over) {
      await this.runIndexMaintenanceIfDue(paths, indexesToBuild, true);
      budget = await this.measureIndexBudget();
    }
    this.budgetStatus = budget;
    if (budget.over) {
      Logger.warn(
        "Skipping codebase index build: index storage limit reached",
        {
          totalBytes: budget.totalBytes,
          maxBytes: budget.maxBytes,
        },
      );
      this.updateProgress({
        progress: 0,
        desc: `Index storage limit reached (${formatIndexBytes(budget.totalBytes)} of ${formatIndexBytes(budget.maxBytes)}); indexing skipped until space is freed`,
        status: "failed",
      });
      if (this.indexingCancellationController === localController) {
        this.indexingCancellationController.abort();
      }
      return;
    }

    for await (const update of this.waitForDBIndex()) {
      this.updateProgress(update);
    }

    await IndexLock.lock(paths.join(", ")); // acquire the index lock to prevent multiple windows to begin indexing
    const indexLockTimestampUpdateInterval = setInterval(
      () => void IndexLock.updateTimestamp(),
      5_000,
    );

    try {
      for await (const update of this.refreshDirs(
        paths,
        localController.signal,
        options,
      )) {
        this.updateProgress(update);

        if (update.status === "failed") {
          await this.sendIndexingErrorTelemetry(update);
        }
      }
    } catch (e: any) {
      console.log(`Failed refreshing codebase index directories: ${e}`);
      await this.handleIndexingError(e);
    }

    await this.runIndexMaintenanceIfDue(paths, indexesToBuild);

    clearInterval(indexLockTimestampUpdateInterval); // interval will also be cleared when window closes before indexing is finished
    await IndexLock.unlock();

    // Directly refresh submenu items
    if (this.messenger) {
      this.messenger.send("refreshSubmenuItems", {
        providers: "all",
      });
    }
    if (this.indexingCancellationController === localController) {
      this.indexingCancellationController.abort();
    }
  }

  public async refreshCodebaseIndexFiles(files: string[]) {
    // Can be cancelled by codebase index but not vice versa
    if (!this.indexingCancellationController.signal.aborted) {
      return;
    }
    // Same no-provider gate as the full refresh: a save must not walk or
    // touch sqlite when nothing would be built from it.
    if ((await this.getIndexesToBuild()).length === 0) {
      return;
    }
    if ((await this.checkIndexBudget()).over) {
      Logger.debug(
        "Skipping single-file index refresh: index storage limit reached",
      );
      return;
    }
    const localController = new AbortController();
    this.indexingCancellationController = localController;

    try {
      for await (const update of this.refreshFiles(files)) {
        this.updateProgress(update);

        if (update.status === "failed") {
          await this.sendIndexingErrorTelemetry(update);
        }
      }
    } catch (e: any) {
      console.log(`Failed refreshing codebase index files: ${e}`);
      await this.handleIndexingError(e);
    }

    // Directly refresh submenu items
    if (this.messenger) {
      this.messenger.send("refreshSubmenuItems", {
        providers: "all",
      });
    }
    if (this.indexingCancellationController === localController) {
      this.indexingCancellationController.abort();
    }
  }

  public async handleIndexingError(e: any) {
    if (e instanceof LLMError && this.messenger) {
      // Need to report this specific error to the IDE for special handling
      void this.messenger.request("reportError", e);
    }

    // broadcast indexing error
    const updateToSend: IndexingProgressUpdate = {
      progress: 0,
      status: "failed",
      desc: e.message,
    };

    this.updateProgress(updateToSend);
    void this.sendIndexingErrorTelemetry(updateToSend);
  }

  public get currentIndexingState(): IndexingProgressUpdate {
    return this.codebaseIndexingState;
  }

  private hasIndexingContextProvider() {
    return !!this.config.contextProviders?.some(
      ({ description: { dependsOnIndexing } }) => dependsOnIndexing,
    );
  }

  private isIndexingConfigSame(
    config1: TntConfig | undefined,
    config2: TntConfig,
  ) {
    return embedModelsAreEqual(
      config1?.selectedModelByRole.embed,
      config2.selectedModelByRole.embed,
    );
  }

  private async handleConfigUpdate({
    config: newConfig,
  }: ConfigResult<TntConfig>) {
    if (newConfig) {
      const ideSettings = await this.ide.getIdeSettings();
      const pauseCodebaseIndexOnStart = ideSettings.pauseCodebaseIndexOnStart;
      if (pauseCodebaseIndexOnStart) {
        this.paused = true;
      }

      const needsReindex = !this.isIndexingConfigSame(this.config, newConfig);

      this.config = newConfig; // IMPORTANT - need to set up top, other methods below use this without passing it in

      // No point in indexing if no codebase context provider
      const hasIndexingProviders = this.hasIndexingContextProvider();
      if (!hasIndexingProviders) {
        return;
      }

      // Skip codebase indexing if not supported
      // No warning message here because would show on ANY config update
      if (!this.config.selectedModelByRole.embed) {
        return;
      }

      if (needsReindex) {
        const dirs = await this.ide.getWorkspaceDirs();
        void this.refreshCodebaseIndex(dirs);
      }
    }
  }
}
