import * as child_process from "child_process";
import * as util from "util";

import { engineServices } from "../../engine/context.js";
import { policySearchIgnorePatterns } from "../../permissions/searchIgnore.js";
import { defaultSearchExcludes } from "../toolOutput.js";

import { walkFiles } from "./walk.js";

const execFilePromise = util.promisify(child_process.execFile);

/** A minimal glob: `**` crosses directories, `*` and `?` stay inside one. */
function globToRegExp(pattern: string): RegExp {
  const body = pattern
    .split("**")
    .map((segment) =>
      segment
        .replace(/[.+^${}()|[\]\\]/g, "\\$&")
        .replace(/\*/g, "[^/]*")
        .replace(/\?/g, "[^/]"),
    )
    .join(".*");
  return new RegExp(`^${body}$`);
}

function matchesFilePattern(pattern: string, relativePath: string): boolean {
  const regex = globToRegExp(pattern);
  if (pattern.includes("/")) return regex.test(relativePath);
  const base = relativePath.split("/").pop() ?? relativePath;
  return regex.test(base) || regex.test(relativePath);
}

/**
 * The permission policies' path refusals join the listing: a rule that denies
 * reading a file must not let a search print that file's contents.
 * Service-less processes (bare unit tests) get no rules.
 */
async function deniedGlobs(): Promise<string[]> {
  try {
    return policySearchIgnorePatterns(
      engineServices().toolPermissions.getState().permissions,
    );
  } catch {
    return [];
  }
}

export async function listCandidateFiles(
  root: string,
  globs: string[],
  filePattern: string | undefined,
  limit: number,
  workspaceRoot: string,
): Promise<{ files: string[]; truncated: boolean }> {
  const patterns = await deniedGlobs();
  if (process.env.TNT_SEARCH_BACKEND === "rg") {
    let listed: string;
    try {
      const { stdout } = await execFilePromise(
        "rg",
        [
          "--files",
          ...globs.flatMap((glob) => ["--glob", glob]),
          ...patterns.flatMap((denied) => ["--glob", `!${denied}`]),
          ".",
        ],
        { maxBuffer: 10 * 1024 * 1024, cwd: root },
      );
      listed = stdout;
    } catch (error) {
      const failure = error as { code?: number; stdout?: string };
      if (failure.code !== 1 || (failure.stdout ?? "").trim()) {
        throw error;
      }
      listed = "";
    }

    let files = listed
      .split("\n")
      // Windows rg outputs `.\src\twice.ts`: normalise separators FIRST, then
      // strip the `./` prefix, so the file_pattern glob matches on every platform.
      .map((file) => file.replace(/\\/g, "/"))
      .map((file) => (file.startsWith("./") ? file.slice(2) : file))
      .filter(Boolean);
    if (filePattern) {
      files = files.filter((file) => matchesFilePattern(filePattern, file));
    }
    files.sort((a, b) => (a < b ? -1 : a > b ? 1 : 0));
    const truncated = files.length > limit;
    return { files: files.slice(0, limit), truncated };
  }

  const walked = walkFiles({
    root,
    workspaceRoot,
    includeGlobs: globs,
    excludeGlobs: defaultSearchExcludes(root),
    deniedGlobs: patterns,
    includeHiddenFiles: true,
    respectIgnoreFiles: true,
  });
  let files = walked.map((file) => file.relative);
  if (filePattern) {
    files = files.filter((file) => matchesFilePattern(filePattern, file));
  }
  files.sort((a, b) => (a < b ? -1 : a > b ? 1 : 0));
  const truncated = files.length > limit;
  return { files: files.slice(0, limit), truncated };
}
