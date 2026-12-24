import { execFile } from "child_process";
import fs from "fs";
import path from "path";
import util from "util";

import { t } from "../i18n/index.js";
import { throwIfAborted } from "./abort.js";
import { formatToolArgument } from "./formatters.js";
import {
  defaultSearchExcludes,
  formatToolError,
  inlineToolResultMaxChars,
  spillToolOutput,
} from "./toolOutput.js";
import { Tool, ToolRunContext } from "./types.js";
import { workspaceRoot as currentWorkspaceRoot } from "../util/workspaceScope.js";

import { engineServices } from "../engine/context.js";
import { policySearchIgnorePatterns } from "../permissions/searchIgnore.js";

import { globFiles as globFilesNative } from "./nativeSearch/glob.js";
import { getActiveSshIde, remoteToolPath } from "../ssh/session.js";
import { checkIfRipgrepIsInstalled } from "./searchCode.js";

const execFilePromise = util.promisify(execFile);

/** How many paths one answer carries; the rest are named as missing. */
const DEFAULT_GLOB_MAX_RESULTS = 1000;

function maxResults(): number {
  const configured = Number(process.env.TNT_GLOB_MAX_RESULTS);
  if (!Number.isFinite(configured) || configured <= 0) {
    return DEFAULT_GLOB_MAX_RESULTS;
  }

  return Math.floor(configured);
}

function modifiedAgo(filePath: string): number {
  try {
    return fs.statSync(filePath).mtimeMs;
  } catch {
    // A file that vanished mid-walk has no age, so it falls to the end rather
    // than failing the whole listing.
    return -1;
  }
}

/**
 * Find files by name, at any depth, without a shell.
 *
 * `List` walks one directory and `Search` reads file contents, so a lookup by
 * name across the tree had neither tool to use. This one is ripgrep's
 * `--files`, which also means the answer is already filtered by what the
 * repository ignores - the same set of files the user's editor shows.
 */
export const globFilesTool: Tool = {
  name: "Glob",
  displayName: "Glob",
  description: `Find files by name pattern at any depth, newest modified first, using ripgrep's file listing: it honours .gitignore, excludes node_modules and .git unless the pattern or path names them, and never reads file contents. Returns at most ${DEFAULT_GLOB_MAX_RESULTS} paths (fewer with head_limit) and says so when it stops, saving the full list to a file whose path the result names - an empty answer means nothing matched, not that the tool gave up. For text inside files use Search; for one directory's entries use List.`,
  parameters: {
    type: "object",
    required: ["pattern"],
    properties: {
      pattern: {
        type: "string",
        description:
          "File name pattern to match, e.g. '**/*.ts' or 'src/**/*.test.tsx'",
      },
      path: {
        type: "string",
        description:
          "Directory to search under (defaults to the current working directory)",
      },
      head_limit: {
        type: "number",
        description: `Maximum number of paths to return (default and ceiling ${DEFAULT_GLOB_MAX_RESULTS})`,
      },
    },
  },
  readonly: true,
  isBuiltIn: true,
  interruptible: "signal",
  preprocess: async (args) => {
    const pattern =
      typeof args?.pattern === "string" ? args.pattern.trim() : "";
    if (!pattern) {
      throw new Error(
        formatToolError({
          what: t("tools.globNeedsPattern"),
          why: "an empty pattern would list the whole tree",
          nextStep: "pass a file name pattern such as '**/*.ts'",
        }),
      );
    }

    return {
      args: { pattern, path: args?.path, head_limit: args?.head_limit },
      preview: [
        {
          type: "text",
          content: `Will find files matching ${formatToolArgument(pattern)}`,
        },
      ],
    };
  },
  run: async (
    args: {
      pattern: string;
      path?: string;
      head_limit?: number;
    },
    context?: ToolRunContext,
  ): Promise<string> => {
    throwIfAborted(context?.signal);
    const pattern = (args.pattern ?? "").trim();
    if (!pattern) {
      throw new Error(
        formatToolError({
          what: t("tools.globNeedsPattern"),
          why: "an empty pattern would list the whole tree",
          nextStep: "pass a file name pattern such as '**/*.ts'",
        }),
      );
    }

    const sshIde = getActiveSshIde();
    if (sshIde) {
      const requested = Number(args.head_limit);
      const limit =
        Number.isFinite(requested) && requested > 0
          ? Math.min(Math.floor(requested), maxResults())
          : maxResults();
      const files = await sshIde.globFiles(pattern, {
        baseDir: remoteToolPath(args.path),
        maxResults: limit,
      });
      return files.join("\n") || `No files match the pattern "${pattern}".`;
    }

    const forceSpawned = process.env.TNT_SEARCH_BACKEND === "rg";
    if (forceSpawned && !(await checkIfRipgrepIsInstalled())) {
      // Falling back to a hand-rolled walk would answer with a different set of
      // files than the repository's own ignore rules describe, so it says what
      // is missing instead. List works without ripgrep.
      throw new Error(
        formatToolError({
          what: t("tools.globNeedsRipgrep"),
          why: "Glob is ripgrep's file listing, so the ignore rules it honours are ripgrep's",
          nextStep:
            "install ripgrep, or use List for one directory and Search for file contents meanwhile",
        }),
      );
    }

    const root = args.path
      ? path.resolve(currentWorkspaceRoot(), args.path)
      : currentWorkspaceRoot();
    if (!fs.existsSync(root)) {
      throw new Error(
        formatToolError({
          what: `path does not exist: ${root}`,
          why: "there is no directory there to list files under",
          nextStep: "check the path, or omit it to search the workspace root",
        }),
      );
    }
    const requested = Number(args.head_limit);
    const limit =
      Number.isFinite(requested) && requested > 0
        ? Math.min(Math.floor(requested), maxResults())
        : maxResults();

    // The permission policies' own path refusals join the listing: a rule
    // that denies reading a file must not let the file list hand the same
    // path over. Service-less processes (bare unit tests) get no rules.
    let deniedGlobs: string[] = [];
    try {
      deniedGlobs = policySearchIgnorePatterns(
        engineServices().toolPermissions.getState().permissions,
      );
    } catch {
      deniedGlobs = [];
    }

    let files: string[] = [];
    if (forceSpawned) {
      let listed: string;
      try {
        const { stdout } = await execFilePromise(
          "rg",
          [
            "--files",
            "--glob",
            pattern,
            ...defaultSearchExcludes(root, pattern).flatMap((excluded) => [
              "--glob",
              `!${excluded}`,
            ]),
            ...deniedGlobs.flatMap((denied) => ["--glob", `!${denied}`]),
            ".",
          ],
          {
            maxBuffer: 10 * 1024 * 1024,
            // A glob with a slash in it is anchored to the working directory, not
            // to the path argument, so searching from anywhere else silently found
            // nothing: `path: "extensions/cli"` with `src/**/*.ts` answered "no
            // files match" while the files were there. Anchor at the directory the
            // caller named, and the pattern means what it says against it. Search
            // "." rather than the absolute root so ripgrep matches globs against
            // relative path segments on every platform; results are resolved back
            // to absolute paths below.
            cwd: root,
          },
        );
        listed = stdout
          .split("\n")
          .map((line) => line.replace(/\r$/, ""))
          .filter(Boolean)
          .map((line) => path.resolve(root, line))
          .join("\n");
      } catch (error) {
        const failure = error as {
          code?: number;
          stdout?: string;
          stderr?: string;
        };
        if (failure.code !== 1 || (failure.stdout ?? "").trim()) {
          throw new Error(
            formatToolError({
              what: `listing files matching "${pattern}" failed`,
              why:
                failure.stderr?.trim() ||
                (error instanceof Error ? error.message : String(error)),
              nextStep:
                "check the pattern's glob syntax and the path, then retry",
            }),
          );
        }
        listed = "";
      }
      files = listed.split("\n").filter(Boolean);
    } else {
      files = globFilesNative({
        root,
        workspaceRoot: currentWorkspaceRoot(),
        pattern,
        excludeGlobs: defaultSearchExcludes(root, pattern),
        deniedGlobs,
        signal: context?.signal,
      }).map((file) => file.path);
    }
    // Newest first, with the path as the tie-break: equal mtimes (a fresh
    // checkout stamps thousands of files alike) must still produce the same
    // order every run, not ripgrep's parallel walk order.
    files.sort(
      (a, b) => modifiedAgo(b) - modifiedAgo(a) || (a < b ? -1 : a > b ? 1 : 0),
    );

    // The path count alone does not bound the answer: 1,000 long paths pass
    // the session's inline budget, where the stream layer would
    // head-preview the list. Trim whole paths to the budget and spill the
    // full listing.
    const charBudget = Math.max(500, inlineToolResultMaxChars() - 600);
    const kept: string[] = [];
    let usedChars = 0;
    for (const file of files.slice(0, limit)) {
      if (kept.length > 0 && usedChars + file.length + 1 > charBudget) {
        break;
      }
      kept.push(file);
      usedChars += file.length + 1;
    }
    const lines = kept.join("\n");

    if (kept.length < files.length) {
      const rest = files.length - kept.length;
      const spillPath = spillToolOutput("Glob", files.join("\n"));
      return `${lines}\n(${rest} more ${rest === 1 ? "file" : "files"} not listed${
        spillPath ? `; full list saved to ${spillPath}` : ""
      } - narrow the pattern or search under a smaller path)`;
    }

    return lines || `No files match the pattern "${pattern}".`;
  },
};
