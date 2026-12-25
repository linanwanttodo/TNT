import * as child_process from "child_process";
import * as fs from "fs";
import * as path from "path";
import * as util from "util";

import type { ToolPolicy } from "@tnt/terminal-security";
import { isWithinWorkspace } from "../permissions/workspacePath.js";
import { throwIfAborted } from "./abort.js";
import { grepFiles, InvalidSearchPatternError } from "./nativeSearch/grep.js";
import {
  defaultSearchExcludes,
  formatToolError,
  inlineToolResultMaxChars,
  sortSearchLines,
  spillToolOutput,
} from "./toolOutput.js";
import { Tool, ToolRunContext } from "./types.js";
import { TntError, TntErrorReason } from "../util/errors.js";
import { parseEnvNumber } from "../util/truncateOutput.js";
import { workspaceRoot } from "../util/workspaceScope.js";
import { findUp } from "find-up";

import { engineServices } from "../engine/context.js";
import { policySearchIgnorePatterns } from "../permissions/searchIgnore.js";
import { getActiveSshIde, remoteToolPath } from "../ssh/session.js";

export { defaultSearchExcludes, sortSearchLines } from "./toolOutput.js";

const execFilePromise = util.promisify(child_process.execFile);

/**
 * No shell here: the pattern, the path and each .gitignore line stay data
 * (ARCHITECTURE-tnt.md section 2).
 */
async function search(
  program: string,
  args: string[],
  cwd?: string,
): Promise<{ stdout: string; stderr: string }> {
  return execFilePromise(program, args, {
    cwd,
    maxBuffer: 10 * 1024 * 1024,
  });
}

async function getGitignorePatterns() {
  const gitIgnorePath = await findUp(".gitignore", { cwd: workspaceRoot() });
  if (!gitIgnorePath) return [];
  const content = fs.readFileSync(gitIgnorePath, "utf-8");
  const ignorePatterns = [];
  for (let line of content.trim().split("\n")) {
    line = line.trim();
    if (line.startsWith("#") || line === "") continue; // ignore comments and empty line
    if (line.startsWith("!")) continue; // ignore negated ignores
    ignorePatterns.push(line);
  }
  return ignorePatterns;
}

// procedure 1: search with ripgrep
//
// The answer cannot change while a process is running, but the tool list is
// rebuilt on every turn, so probing it per turn would spawn a subprocess each
// time. The result is cached for the life of the process.
let ripgrepProbe: Promise<boolean> | undefined;

export async function checkIfRipgrepIsInstalled(): Promise<boolean> {
  ripgrepProbe ??= (async () => {
    try {
      await search("rg", ["--version"]);
      return true;
    } catch {
      return false;
    }
  })();
  return ripgrepProbe;
}

/** Clears the cached probe so a test can force a different answer. */
export function resetRipgrepProbeCache(): void {
  ripgrepProbe = undefined;
}

/**
 * The path globs the permission policies refuse, read from the permission
 * service when one is running. A bare test process has no service; that is
 * no rules, not a failure.
 */
/** Set `TNT_SEARCH_BACKEND=rg` to force the spawned ripgrep/grep fallback. */
function useSpawnedSearchBackend(): boolean {
  return process.env.TNT_SEARCH_BACKEND === "rg";
}

/** Runs the available search backend and returns both output streams. */
async function runSearchBackend(
  pattern: string,
  searchPath: string,
  filePattern: string | undefined,
  signal?: AbortSignal,
): Promise<{ stdout: string; stderr: string }> {
  const deniedGlobs = await deniedSearchGlobs();
  if (!useSpawnedSearchBackend()) {
    try {
      const matches = await grepFiles({
        root: searchPath,
        workspaceRoot: workspaceRoot(),
        pattern,
        filePattern,
        excludeGlobs: defaultSearchExcludes(searchPath, filePattern),
        deniedGlobs,
        signal,
      });
      return { stdout: matches.join("\n"), stderr: "" };
    } catch (error) {
      if (error instanceof InvalidSearchPatternError) throw error;
      // Anything the in-process search could not handle falls back to the
      // spawned program rather than failing the tool call.
    }
  }
  const runner = (await checkIfRipgrepIsInstalled())
    ? searchWithRipgrep
    : searchWithGrepOrFindstr;
  return runner(pattern, searchPath, filePattern, deniedGlobs);
}

async function deniedSearchGlobs(): Promise<string[]> {
  try {
    return policySearchIgnorePatterns(
      engineServices().toolPermissions.getState().permissions,
    );
  } catch {
    return [];
  }
}

async function searchWithRipgrep(
  pattern: string,
  searchPath: string,
  filePattern?: string,
  deniedGlobs: string[] = [],
) {
  const args = ["--line-number", "--with-filename", "--color", "never"];

  // The policy's own refusals ride in the base arguments, so the fallback run
  // that drops the .gitignore lines still keeps them: a deny rule is the
  // user's decision, not a best-effort filter.
  for (const denied of deniedGlobs) {
    args.push("--glob", `!${denied}`);
  }
  for (const excluded of defaultSearchExcludes(searchPath, filePattern)) {
    args.push("--glob", `!${excluded}`);
  }

  if (filePattern) {
    args.push("--glob", filePattern);
  }

  const ignorePatterns = await getGitignorePatterns();
  const withIgnores = [...args];
  for (const ignorePattern of ignorePatterns) {
    withIgnores.push("--glob", `!${ignorePattern}`);
  }
  withIgnores.push("--", pattern, searchPath);

  // The same anchoring as the file listing: `--glob` filters match against the
  // working directory, so a search of another directory with a `file_pattern`
  // like `src/**/*.ts` filtered every file out. Search from the directory the
  // caller named.
  try {
    return await search("rg", withIgnores, searchPath);
  } catch (error) {
    // `rg` exits 1 for a search that simply finds nothing, which the caller
    // reads as an empty answer. Any other failure while the ignore list is
    // applied is worth a second run without it: one line the glob parser
    // refuses - `[[`, a Windows path - used to end the whole search, so a
    // repository nobody can edit .gitignore in lost code search entirely.
    if (
      ignorePatterns.length === 0 ||
      (error as { code?: number }).code === 1
    ) {
      throw error;
    }
    const results = await search(
      "rg",
      [...args, "--", pattern, searchPath],
      searchPath,
    );
    return {
      ...results,
      stderr: [
        `searched without the ${ignorePatterns.length} .gitignore line(s) as filters: ripgrep rejected at least one of them, so ignored paths may appear in these results`,
        results.stderr,
      ]
        .filter(Boolean)
        .join("\n"),
    };
  }
}

// procedure 2: search with grep on unix or findstr on windows
async function searchWithGrepOrFindstr(
  pattern: string,
  searchPath: string,
  filePattern?: string,
  deniedGlobs: string[] = [],
) {
  const isWindows = process.platform === "win32";
  const ignorePatterns = await getGitignorePatterns();
  if (isWindows) {
    // findstr has no way to exclude paths, so the ignore list is not used here.
    const fileSpec = filePattern ? filePattern : "*";
    return await search(
      "findstr",
      ["/S", "/N", "/P", "/R", pattern, fileSpec],
      searchPath,
    );
  }
  const args = ["-R", "-n", "-H", "-I"];
  for (const excluded of defaultSearchExcludes(searchPath, filePattern)) {
    const dir = excluded.split("/")[1];
    args.push(`--exclude-dir=${dir}`);
  }
  for (const ignorePattern of ignorePatterns) {
    // use both exclude and exclude-dir because ignorePattern can be a file or directory
    args.push(`--exclude=${ignorePattern}`, `--exclude-dir=${ignorePattern}`);
  }
  // The policy's own refusals survive the fallback for the same reason they
  // ride in the base rg arguments: a deny rule is a decision, not a filter.
  for (const denied of deniedGlobs) {
    args.push(`--exclude=${denied}`);
  }
  // --include matches file names, not whole paths: the path-shaped form the
  // shell pipeline used needs a second program fed by a pipe.
  if (filePattern) {
    args.push(`--include=${filePattern}`);
  }
  args.push("--", pattern, ".");
  return await search("grep", args, searchPath);
}

// Output truncation defaults
const DEFAULT_SEARCH_MAX_RESULTS = 100;
const DEFAULT_SEARCH_MAX_RESULT_CHARS = 1000; // Max chars per result line
/** A caller may ask for fewer lines; asking for more than this is not honoured. */
const MAX_SEARCH_HEAD_LIMIT = 500;

function getSearchMaxResults(): number {
  return parseEnvNumber(
    process.env.TNT_SEARCH_CODE_MAX_RESULTS,
    DEFAULT_SEARCH_MAX_RESULTS,
  );
}

function resolveMaxResults(requested: unknown): number {
  const value = Number(requested);
  if (!Number.isFinite(value) || value <= 0) return getSearchMaxResults();
  return Math.min(Math.floor(value), MAX_SEARCH_HEAD_LIMIT);
}

function getSearchMaxResultChars(): number {
  return parseEnvNumber(
    process.env.TNT_SEARCH_CODE_MAX_RESULT_CHARS,
    DEFAULT_SEARCH_MAX_RESULT_CHARS,
  );
}

async function runRemoteSearch(
  args: {
    pattern: string;
    path?: string;
    file_pattern?: string;
    head_limit?: number;
  },
  sshIde: ReturnType<typeof getActiveSshIde> & object,
): Promise<string> {
  const maxResults = resolveMaxResults(args.head_limit);
  const stdout = await sshIde.searchText(args.pattern, {
    baseDir: remoteToolPath(args.path),
    filePattern: args.file_pattern,
    maxResults,
  });
  if (!stdout.trim()) {
    return `No matches found for pattern "${args.pattern}"${
      args.file_pattern ? ` in files matching "${args.file_pattern}"` : ""
    }.`;
  }
  const lines = sortSearchLines(
    stdout.split("\n").filter((line) => line.length > 0),
  ).slice(0, maxResults);
  return `Search results for pattern "${args.pattern}"${
    args.file_pattern ? ` in files matching "${args.file_pattern}"` : ""
  }:\n\n${lines.join("\n")}`;
}

export const searchCodeTool: Tool = {
  name: "Search",
  displayName: "Search",
  description: `Search the codebase using ripgrep (rg) for a specific pattern.
Returns at most ${DEFAULT_SEARCH_MAX_RESULTS} lines by default, overridable with head_limit, sorted by path and line number, and drops any match line longer than ${DEFAULT_SEARCH_MAX_RESULT_CHARS} characters - when it drops something, the result says so rather than claiming there were no matches, and the full match list is saved to a file whose path the result names. node_modules and .git are excluded unless the path or file_pattern names them. It searches the content of files, not their names: file names in one directory come from List, and a name lookup across the tree from Bash.`,
  parameters: {
    type: "object",
    required: ["pattern"],
    properties: {
      pattern: {
        type: "string",
        description: "The search pattern to look for",
      },
      path: {
        type: "string",
        description: "The path to search in (defaults to current directory)",
      },
      file_pattern: {
        type: "string",
        description: "Optional file pattern to filter results (e.g., '*.ts')",
      },
      head_limit: {
        type: "number",
        description: `Maximum number of result lines to return (default ${DEFAULT_SEARCH_MAX_RESULTS}, ceiling ${MAX_SEARCH_HEAD_LIMIT})`,
      },
    },
  },
  readonly: true,
  isBuiltIn: true,
  interruptible: "signal",
  /**
   * A search reads whatever the pattern matches, including files outside the
   * project when the caller names a target there. The rule that allows Search
   * speaks for the workspace, so a call that leaves it still needs the human.
   */
  evaluateToolCallPolicy: (
    basePolicy: ToolPolicy,
    parsedArgs: Record<string, unknown>,
  ): ToolPolicy => {
    if (basePolicy === "disabled") {
      return basePolicy;
    }
    const named = parsedArgs.path;
    const target =
      typeof named === "string" && named.trim() !== ""
        ? named
        : workspaceRoot();
    return isWithinWorkspace(target) ? basePolicy : "allowedWithPermission";
  },
  preprocess: async (args) => {
    if (typeof args.pattern !== "string" || args.pattern === "") {
      throw new Error(
        formatToolError({
          what: "pattern is required",
          why: "there is nothing to search for",
          nextStep: "pass the text or regular expression as pattern",
        }),
      );
    }
    const truncatedPattern =
      args.pattern.length > 50
        ? args.pattern.substring(0, 50) + "..."
        : args.pattern;
    return {
      args,
      preview: [
        {
          type: "text",
          content: `Will search for: "${truncatedPattern}"`,
        },
      ],
    };
  },
  run: async (
    args: {
      pattern: string;
      path?: string;
      file_pattern?: string;
      head_limit?: number;
    },
    context?: ToolRunContext,
  ): Promise<string> => {
    throwIfAborted(context?.signal);
    if (typeof args.pattern !== "string" || args.pattern === "") {
      throw new TntError(
        TntErrorReason.Unspecified,
        formatToolError({
          what: "pattern is required",
          why: "there is nothing to search for",
          nextStep: "pass the text or regular expression as pattern",
        }),
      );
    }
    const sshIde = getActiveSshIde();
    if (sshIde) {
      return runRemoteSearch(args, sshIde);
    }

    const searchPath = path.resolve(workspaceRoot(), args.path || ".");
    if (!fs.existsSync(searchPath)) {
      throw new TntError(
        TntErrorReason.Unspecified,
        formatToolError({
          what: `path does not exist: ${searchPath}`,
          why: "there is nothing at that path to search",
          nextStep: "check the path, or omit it to search the workspace root",
        }),
      );
    }

    let stdout = "",
      stderr = "";
    try {
      ({ stdout, stderr } = await runSearchBackend(
        args.pattern,
        searchPath,
        args.file_pattern,
        context?.signal,
      ));

      // A warning (the .gitignore fallback) rides along with the results
      // instead of replacing them: returning raw stdout here used to bypass
      // every limit below, handing the session an unbounded dump.
      const warning = stderr ? `Warning during search: ${stderr}\n\n` : "";

      if (!stdout.trim()) {
        return `${warning}No matches found for pattern "${args.pattern}"${
          args.file_pattern ? ` in files matching "${args.file_pattern}"` : ""
        }.`;
      }

      // Split the results into lines and limit the number of results
      const maxResults = resolveMaxResults(args.head_limit);
      const maxResultChars = getSearchMaxResultChars();

      const matchLines = sortSearchLines(
        stdout.split("\n").filter((line) => line.length > 0),
      );
      const lines = matchLines.filter((line) => line.length <= maxResultChars);
      const droppedLongLines = matchLines.length - lines.length;

      if (lines.length === 0) {
        // Matches existed and every one of them was too long to show. Answering
        // "no matches" here tells the model its pattern was wrong, and it goes
        // and re-searches for something that was found the first time.
        const spillPath = spillToolOutput("Search", matchLines.join("\n"));
        return `${warning}Matches found for pattern "${args.pattern}"${
          args.file_pattern ? ` in files matching "${args.file_pattern}"` : ""
        }, but all ${droppedLongLines} line(s) are longer than the ${maxResultChars}-character limit. Narrow the pattern or search a smaller path.${
          spillPath ? ` The full matches were saved to ${spillPath}.` : ""
        }`;
      }

      // The line count alone does not bound the answer: 100 lines of 1,000
      // characters is 100k, past the session's inline budget, where the
      // stream layer would head-preview it. Trim whole lines to the budget
      // (reserving room for the header and the truncation note) and spill
      // the full match list.
      const header = `Search results for pattern "${args.pattern}"${
        args.file_pattern ? ` in files matching "${args.file_pattern}"` : ""
      }:\n\n`;
      const charBudget = Math.max(
        500,
        inlineToolResultMaxChars() - warning.length - header.length - 600,
      );
      const limitedLines: string[] = [];
      let usedChars = 0;
      for (const line of lines.slice(0, maxResults)) {
        if (
          limitedLines.length > 0 &&
          usedChars + line.length + 1 > charBudget
        ) {
          break;
        }
        limitedLines.push(line);
        usedChars += line.length + 1;
      }
      const resultText = limitedLines.join("\n");

      const notes: string[] = [];
      if (limitedLines.length < lines.length) {
        notes.push(`showing ${limitedLines.length} of ${lines.length} matches`);
      }
      if (droppedLongLines > 0) {
        notes.push(
          `${droppedLongLines} match line(s) over ${maxResultChars} characters were not shown`,
        );
      }
      if (notes.length > 0) {
        const spillPath = spillToolOutput("Search", matchLines.join("\n"));
        if (spillPath) {
          notes.push(
            `full match list saved to ${spillPath} - Read or Search that file for the rest, or narrow the pattern`,
          );
        }
      }
      const truncationMessage =
        notes.length > 0 ? `\n\n[Results truncated: ${notes.join("; ")}]` : "";

      return `${warning}${header}${resultText}${truncationMessage}`;
    } catch (error: any) {
      if (error instanceof TntError) {
        throw error;
      }
      if (error.code === 1) {
        return `No matches found for pattern "${args.pattern}"${
          args.file_pattern ? ` in files matching "${args.file_pattern}"` : ""
        }.`;
      }
      const detail =
        (typeof error?.stderr === "string" && error.stderr.trim()) ||
        (error instanceof Error ? error.message : String(error));
      throw new Error(
        formatToolError({
          what: `search for "${args.pattern}" could not run`,
          why: detail,
          nextStep:
            "if the pattern is a regular expression, check its syntax; otherwise narrow the path and retry",
        }),
      );
    }
  },
};
