import { ConfigHandler } from "../config/ConfigHandler.js";
import type { IContextProvider } from "../index.js";
import { LLMLogger } from "../llm/logger.js";
import { canonicalPath } from "../util/canonicalPath.js";
import FileSystemIde from "../util/filesystem.js";
import { logger } from "../util/log.js";
import { localPathToUri } from "../util/pathToUri.js";
import { parseEnvNumber } from "../util/truncateOutput.js";
import { workspaceRoot as currentWorkspaceRoot } from "../util/workspaceScope.js";
import { isSshSession } from "../ssh/session.js";

/** Wait before the automatic build so opening a project stays instant. */
export const DEFAULT_AUTO_INDEX_DELAY_MS = 1_500;
/** Workspaces larger than this are left for a manual `/index`. */
export const DEFAULT_AUTO_INDEX_MAX_FILES = 5_000;

function parseDelayMs(value: string | undefined): number {
  if (!value) {
    return DEFAULT_AUTO_INDEX_DELAY_MS;
  }
  const parsed = Number.parseInt(value, 10);
  return Number.isFinite(parsed) && parsed >= 0
    ? parsed
    : DEFAULT_AUTO_INDEX_DELAY_MS;
}

/**
 * Whether the config this workspace loads selects the codebase provider.
 *
 * The indexer writes into the global directory for whatever workspace it is
 * pointed at, so a session that never configured codebase context gets nothing
 * written on its behalf: the walk is only paid for by a session that asked for
 * it.
 */
export async function selectsCodebaseProvider(
  workspaceDir: string,
): Promise<boolean> {
  const workspace = localPathToUri(canonicalPath(workspaceDir));
  const configHandler = new ConfigHandler(
    new FileSystemIde(workspace, "cli"),
    new LLMLogger(),
  );
  const { config } = await configHandler.loadConfig();
  return (config?.contextProviders ?? []).some(
    (provider: IContextProvider) => provider.description.title === "codebase",
  );
}

/**
 * Starts the codebase index when the session opens, instead of inside the first
 * turn that asks a question about the code.
 *
 * `startIndexing` is the same background build `/index` runs: it returns before
 * the walk lands, a search that arrives during it joins the run, and a second
 * call joins rather than doubling. `TNT_WARM_RETRIEVAL=0` (or
 * `TNT_AUTO_INDEX=off`) turns it off; the config check above is what keeps a
 * repository someone opened to ask one question from growing an index.
 *
 * The build is delayed (`TNT_AUTO_INDEX_DELAY_MS`, default 1.5s) and capped at
 * `TNT_AUTO_INDEX_MAX_FILES` files (default 5000) so a large repository neither
 * slows startup nor fills the disk on opening; `/index` still builds it on
 * request.
 *
 * Returns whether a build was scheduled, so the caller (and a test) can tell a
 * skipped warm-up from a running one.
 */
export async function warmRetrieval(
  workspaceDir: string = currentWorkspaceRoot(),
): Promise<boolean> {
  if (isSshSession()) {
    return false;
  }
  if (
    process.env.TNT_WARM_RETRIEVAL === "0" ||
    process.env.TNT_AUTO_INDEX === "0" ||
    process.env.TNT_AUTO_INDEX === "off"
  ) {
    return false;
  }
  try {
    if (!(await selectsCodebaseProvider(workspaceDir))) {
      return false;
    }
  } catch (error) {
    logger.debug(
      "Retrieval warm-up skipped: no config to read",
      error as Error,
    );
    return false;
  }

  const maxFiles = parseEnvNumber(
    process.env.TNT_AUTO_INDEX_MAX_FILES,
    DEFAULT_AUTO_INDEX_MAX_FILES,
  );
  const delayMs = parseDelayMs(process.env.TNT_AUTO_INDEX_DELAY_MS);
  const start = async () => {
    try {
      const { getRetrievalService } = await import("./service.js");
      getRetrievalService(workspaceDir).startIndexing({ maxFiles });
    } catch (error) {
      logger.debug("Retrieval warm-up failed", error as Error);
    }
  };
  if (delayMs > 0) {
    const timer = setTimeout(() => void start(), delayMs);
    if (typeof timer.unref === "function") {
      timer.unref();
    }
  } else {
    await start();
  }
  return true;
}
