import fs from "fs";
import path from "path";

import { TELEMETRY_SERVICE_NAME } from "core/telemetry/telemetryService.js";
import { describe, expect, it } from "vitest";

/**
 * The product is called TNT, but a few identifiers still say continue-cli.
 * This scans the sources so a new one cannot slip in unnoticed, and so the
 * remaining ones stay deliberate.
 */
const ALLOWED: Record<string, string> = {};

function sourceFiles(root: string): string[] {
  const found: string[] = [];
  for (const entry of fs.readdirSync(root, { withFileTypes: true })) {
    const full = path.join(root, entry.name);
    if (entry.isDirectory()) {
      found.push(...sourceFiles(full));
      continue;
    }
    if (!/\.tsx?$/.test(entry.name) || /\.test\.tsx?$/.test(entry.name))
      continue;
    found.push(full);
  }
  return found;
}

describe("product naming", () => {
  it("reports itself as tnt-cli to the telemetry backend", () => {
    expect(TELEMETRY_SERVICE_NAME).toBe("tnt-cli");
  });

  const sourceRoots = () => {
    const packageRoot = process.cwd();
    return [{ dir: path.join(packageRoot, "src"), prefix: "src" }];
  };

  const keyOf = (file: string, prefix: string, dir: string) =>
    `${prefix}/${path.relative(dir, file).split(path.sep).join("/")}`;

  it("has no unexpected continue-cli identifier left in the sources", () => {
    const offenders: string[] = [];
    for (const { dir, prefix } of sourceRoots()) {
      for (const file of sourceFiles(dir)) {
        const relative = keyOf(file, prefix, dir);
        if (ALLOWED[relative]) continue;
        if (fs.readFileSync(file, "utf-8").includes("continue-cli")) {
          offenders.push(relative);
        }
      }
    }

    expect(offenders).toEqual([]);
  });

  it("keeps the allowlist honest: every entry still needs it", () => {
    const packageRoot = process.cwd();
    const stale = Object.keys(ALLOWED).filter((relative) => {
      const file = relative.startsWith("core/")
        ? path.join(packageRoot, "..", "..", relative)
        : path.join(packageRoot, relative);
      return !fs.readFileSync(file, "utf-8").includes("continue-cli");
    });

    expect(stale).toEqual([]);
  });
});

/**
 * The environment names are an interface: CI jobs, hook scripts and users set
 * them, so every name read from the environment is pinned here and a new one
 * has to be documented before it can be read.
 *
 * `TNT_` is the only prefix this product reads any more. The single remaining
 * `CONTINUE_` name is `CONTINUE_PROJECT_DIR`, which is read nowhere: it is
 * written into the environment of a hook script the user authored, so it goes
 * out beside `TNT_PROJECT_DIR` for one major version and then stops.
 */
const ENVIRONMENT_INTERFACE = [
  "CLAUDE_CODE_PERMISSION_MODE",
  "CLAUDE_CODE_SSE_PORT",
  "TNT_ACP_WORKER_ENTRY",
  "TNT_ALLOW_ANY_ATTACHMENT_PATH",
  "TNT_ALT_SCREEN",
  "TNT_API_BASE",
  "TNT_AST_SEARCH_MAX_FILES",
  // TNT_ATTACHMENTS_DIR is read by core's attachment store and permission
  // workspace path, not by this package's sources.
  "TNT_AUTO_INDEX",
  "TNT_AUTO_INDEX_DELAY_MS",
  "TNT_AUTO_INDEX_MAX_FILES",
  "TNT_AUTO_UPDATED",
  "TNT_BASH_MAX_OUTPUT_CHARS",
  "TNT_BASH_MAX_OUTPUT_LINES",
  "TNT_BROWSER_ENDPOINT",
  "TNT_BWRAP",
  "TNT_CACHE_GAP_MS",
  "TNT_CACHE_HIT_FLOOR",
  "TNT_CODE_MODE",
  "TNT_COMPACT_CEILING",
  "TNT_COMPACT_PREPARE_RATIO",
  "TNT_COMPACT_PREPARE_TIMEOUT_MS",
  "TNT_COMPACT_RETAIN",
  "TNT_COPY_ON_SELECT",
  "TNT_RIGHT_CLICK_MENU",
  "TNT_DEFER_MCP_TOOLS",
  "TNT_DIFF_MAX_OUTPUT_LENGTH",
  "TNT_DISABLE_RTK",
  "TNT_DISABLE_SETTINGS_MIGRATION",
  "TNT_DISABLE_WORKSPACE_CHECKPOINTS",
  "TNT_ENABLE_MOUSE",
  "TNT_ENABLE_TELEMETRY",
  "TNT_FETCH_MAX_OUTPUT_LENGTH",
  "TNT_GLOBAL_DIR",
  "TNT_HOME",
  "TNT_GLOB_MAX_RESULTS",
  "TNT_HEADLESS_TIMEOUT",
  "TNT_HYPERLINKS",
  "TNT_IMAGE_API_BASE",
  "TNT_IMAGE_API_KEY",
  "TNT_IMAGE_GENERATION",
  "TNT_IMAGE_MODEL",
  "TNT_KEY_PERF",
  "TNT_LOG_LEVEL",
  "TNT_LSP_IDLE_TIMEOUT_MS",
  "TNT_MANAGED_RULES_DIR",
  "TNT_MAX_TOOL_RESULT_CHARS",
  "TNT_MCP_CALL_TIMEOUT_MS",
  "TNT_MCP_IDLE_TIMEOUT_MS",
  "TNT_MCP_RETRY_DELAY_MS",
  "TNT_NOTIFY",
  "TNT_OSC_CLIPBOARD",
  "TNT_METRICS_ENABLED",
  "TNT_PERMISSION_MODE",
  "TNT_PERSISTENT_SHELL",
  "TNT_PLUGINS_DIR",
  "TNT_CLAUDE_PLUGINS_DIR",
  "TNT_READ_FILE_MAX_OUTPUT_CHARS",
  "TNT_READ_FILE_MAX_OUTPUT_LINES",
  "TNT_REDUCED_MOTION",
  "TNT_REMOTE",
  "TNT_SANDBOX",
  "TNT_SANDBOX_NETWORK",
  "TNT_INDEX_MAX_BYTES",
  "TNT_INDEX_RECONCILE_INTERVAL_MS",
  "TNT_INDEX_TTL_DAYS",
  "TNT_INPUT_HISTORY_DIR",
  "TNT_INSTALL_ID",
  // TNT_SEARCH_BACKEND=rg forces Search/AstSearch/Glob back onto spawned
  // ripgrep; the in-process walker is the default.
  "TNT_SEARCH_BACKEND",
  "TNT_SEARCH_CODE_MAX_RESULTS",
  "TNT_SESSION_MAX_BYTES",
  "TNT_STORAGE_CAPS",
  "TNT_SESSION_SNAPSHOT_EVERY",
  "TNT_STREAM_IDLE_TIMEOUT_MS",
  "TNT_STREAM_REVEAL",
  "TNT_SUBAGENT_CONCURRENCY",
  "TNT_SERVE_TOKEN",
  "TNT_SYMBOLS",
  "TNT_SYMBOL_INDEX",
  "TNT_SEARCH_CODE_MAX_RESULT_CHARS",
  "TNT_TEAM_BUDGET_TOKENS",
  "TNT_TEAM_BUDGET_USD",
  "TNT_TEAM_CONCURRENCY",
  "TNT_TEAM_LEGACY",
  "TNT_TEAM_MEMBER_TIMEOUT_MS",
  "TNT_TEST",
  "TNT_TEST_SESSION_ID",
  "TNT_THEME",
  "TNT_TOOL_EVICTION_KEEP",
  "TNT_TOOL_EVICTION_TOKENS",
  "TNT_TOOL_OUTPUT_MAX_LINES",
  "TNT_TOOL_RESULT_CACHE_IDLE_ITERATIONS",
  "TNT_TOOL_RESULT_CACHE_MAX_BYTES",
  "TNT_TOOL_RESULT_CACHE_MAX_ENTRIES",
  "TNT_TRANSCRIPTION_API_BASE",
  "TNT_TRANSCRIPTION_API_KEY",
  "TNT_TRANSCRIPTION_MODEL",
  "TNT_TRUST_PROJECT",
  "TNT_USAGE_DIR",
  "TNT_USER_ID",
  "TNT_USE_BEDROCK",
  "TNT_VOICE_LOCALE",
  "TNT_VOICE_MODEL",
  "TNT_WARM_RETRIEVAL",
  "TNT_DEBUG_STDIN",
  "TNT_WEB_SEARCH_KEY",
  "TNT_WEB_SEARCH_URL",
  "TNT_WEB_SEARCH_HOSTS",
  // Engine sources that moved from the CLI into `core/` keep reading these.
  "TNT_ATTACHMENTS_DIR",
  "TNT_CLI_BIN_DIR",
  "TNT_CLI_HOME",
  "TNT_CLI_PATH",
  "TNT_DEV_DATA",
  "TNT_RETENTION",
  "TNT_SCHEDULED_DIR",
  "TNT_TEST_API_KEY",
  "TNT_TREE_SITTER_WASMS_DIR",
];

/**
 * Env names are read where the code lives, and the shared modules that moved to
 * `core/` are still part of this host's environment interface: the base URL and
 * the global directory, the plugin storage roots (including the Claude Code
 * tree read as a migration source) and the search endpoint with its allowlist.
 * The file and retrieval tools carried their own tuning knobs with them - the
 * browser endpoint, the fetch, diff, read and tool-result caps - so they are
 * scanned here too. Scanning them keeps the list a record of what this package
 * reads rather than of what happens to sit under `src/` today.
 */
const SHARED_ENV_SOURCES = [
  "core/util/env.ts",
  "core/util/log.ts",
  "core/util/globalDir.ts",
  "core/util/urlGuard.ts",
  "core/plugins/directories.ts",
  "core/tools/browserClient.ts",
  "core/tools/fetch.ts",
  "core/tools/readFile.ts",
  "core/tools/toolOutput.ts",
  "core/tools/viewDiff.ts",
  "core/tools/webSearch.ts",
  "core/retrieval/service.ts",
  "core/indexing/indexMaintenance.ts",
].map((relative) => path.resolve(process.cwd(), "..", "..", relative));

describe("environment interface", () => {
  it("reads exactly the documented set of TNT_ and CONTINUE_ names", () => {
    const packageRoot = process.cwd();
    const names = new Set<string>();
    for (const file of [
      ...sourceFiles(path.join(packageRoot, "src")),
      ...sourceFiles(path.resolve(packageRoot, "..", "..", "core")).filter(
        (file) => !/\.(test|vitest)\.tsx?$/.test(file),
      ),
      ...SHARED_ENV_SOURCES,
    ]) {
      const content = fs.readFileSync(file, "utf-8");
      for (const match of content.matchAll(
        /(?:process\.env(?:\.|\[")|env\.)((?:TNT_|CONTINUE_|CLAUDE_CODE_)[A-Z_]+)/g,
      )) {
        names.add(match[1]);
      }
    }

    expect([...names].sort()).toEqual([...ENVIRONMENT_INTERFACE].sort());
  });

  it("carries no stale home directory or site reference", () => {
    const packageRoot = process.cwd();
    const offenders = sourceFiles(path.join(packageRoot, "src"))
      .filter((file) => {
        const content = fs.readFileSync(file, "utf-8");
        return (
          content.includes("continue.dev") || content.includes("/.continue/")
        );
      })
      .map((file) =>
        path.relative(packageRoot, file).split(path.sep).join("/"),
      );

    expect(offenders).toEqual([]);
  });

  /**
   * A flag name declared by both the root command and a subcommand is not a
   * harmless duplicate: commander hands the subcommand action the parent's
   * absence, so `tnt review --format json` reached the review code with no format
   * at all and silently produced text. `review` is the fix that proves the shape;
   * this guard keeps the class from coming back.
   */
  /**
   * `review --format` is the one name a subcommand shares with the root command.
   * The value never arrived on the subcommand's own options, which is the bug that
   * made `tnt review --format json` print text; the action reads either place
   * now, so this name is tolerated knowingly. Any new overlap fails the guard.
   */
  const ALLOWED_ROOT_NAME_OVERLAPS = ["review --format"];

  describe("commander option names", () => {
    const flagsOf = (text: string) =>
      new Set([...text.matchAll(/"--([a-z][a-z0-9-]+)/g)].map((m) => m[1]));

    it("gives no subcommand a flag name the root command already owns", () => {
      const source = [
        "src/index.ts",
        path.join("src", "commands", "reviewCommand.ts"),
      ]
        .map((file) => fs.readFileSync(path.join(process.cwd(), file), "utf-8"))
        .join("\n");
      const parts = source.split(/\.command\(\s*"([a-z][a-z0-9-]*)/);
      const root = flagsOf(parts[0]);

      const collisions: string[] = [];
      for (let i = 1; i < parts.length; i += 2) {
        const command = parts[i];
        const body = parts[i + 1] ?? "";
        for (const flag of flagsOf(body)) {
          if (root.has(flag)) {
            collisions.push(`${command} --${flag}`);
          }
        }
      }

      expect(collisions).toEqual(ALLOWED_ROOT_NAME_OVERLAPS);
    });
  });
});
