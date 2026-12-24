import fs from "fs";

import { describeSearchFailure } from "core/edit/searchAndReplace/findSearchMatch.js";
import { t } from "core/i18n/index.js";
import {
  isWithinWorkspace,
  resolveWithinWorkspace,
} from "core/permissions/workspacePath.js";
import { markFileAsSeen } from "core/tools/fileState.js";
import { formatToolError } from "core/tools/toolOutput.js";
import { Tool } from "core/tools/types.js";
import {
  readWorkspaceTextFileIfExists,
  writeWorkspaceTextFile,
} from "core/tools/workspaceFiles.js";

import { scheduleFileRefresh } from "../retrieval/writeRefresh.js";
import { snapshotBeforeWrite } from "../session/checkpoints.js";

/**
 * A patch that names several files at once.
 *
 * `Edit` and `MultiEdit` work on one file, so a change that crosses files costs
 * one call - and one approval - per file, and a half-applied set is left behind
 * when the third one fails. This grammar is the shape `git apply` reads, which
 * is what a model has already seen in its training: file by file, removed lines
 * and added lines, with `@@` naming the surrounding context.
 */
export interface PatchHunk {
  context?: string;
  remove: string[];
  add: string[];
}

export interface PatchedFile {
  kind: "add" | "update" | "delete";
  path: string;
  added?: string[];
  hunks?: PatchHunk[];
}

class PatchFormatError extends Error {}

function fail(message: string): never {
  throw new PatchFormatError(message);
}

function hunkFailure(
  filePath: string,
  current: string[],
  anchor: string,
  reason: string,
): never {
  return fail(
    t("tools.patchRebaseFailed", {
      reason,
      context: describeSearchFailure(current.join("\n"), anchor),
    }),
  );
}

/**
 * Read one file section of the patch: the lines that follow `*** Add File:` or
 * `*** Update File:` until the next section or the end marker.
 */
function readSection(
  lines: string[],
  start: number,
): { body: string[]; next: number } {
  const body: string[] = [];

  let index = start;
  while (
    index < lines.length &&
    !lines[index].startsWith("*** Update File:") &&
    !lines[index].startsWith("*** Add File:") &&
    !lines[index].startsWith("*** Delete File:") &&
    !lines[index].startsWith("*** End Patch")
  ) {
    body.push(lines[index]);
    index++;
  }

  return { body, next: index };
}

function parseUpdateBody(body: string[]): PatchHunk[] {
  const hunks: PatchHunk[] = [];
  let current: PatchHunk = { remove: [], add: [] };
  let opened = false;

  for (const line of body) {
    if (line.startsWith("@@")) {
      if (opened) {
        hunks.push(current);
      }
      current = { context: line.slice(2).trim(), remove: [], add: [] };
      opened = true;
      continue;
    }

    if (line.startsWith("-")) {
      opened = true;
      current.remove.push(line.slice(1));
      continue;
    }

    if (line.startsWith("+")) {
      opened = true;
      current.add.push(line.slice(1));
      continue;
    }

    // An unmarked line is context the patch quotes to locate the change. A
    // second one in the same hunk means the writer stopped matching the grammar,
    // so it is an error rather than a line to insert.
    if (line.trim() !== "") {
      if (current.context === undefined) {
        current.context = line;
      } else {
        fail(`unrecognized line in an Update File section: ${line}`);
      }
    }
  }

  if (opened) {
    hunks.push(current);
  }

  return hunks;
}

/** Turn the patch text into the files it names, or say what is malformed. */
export function parseApplyPatch(patch: string): PatchedFile[] {
  const lines = patch.split("\n");
  if (!lines.some((line) => line.trim() === "*** Begin Patch")) {
    fail("the patch does not start with '*** Begin Patch'");
  }

  const files: PatchedFile[] = [];
  let index = 0;

  while (index < lines.length) {
    const line = lines[index];

    if (
      line.startsWith("*** Update File:") ||
      line.startsWith("*** Add File:") ||
      line.startsWith("*** Delete File:")
    ) {
      const kind = line.startsWith("*** Add")
        ? "add"
        : line.startsWith("*** Delete")
          ? "delete"
          : "update";
      const target = line.slice(line.indexOf(":") + 1).trim();
      if (!target) {
        fail(`a ${kind} section names no file`);
      }

      const { body, next } = readSection(lines, index + 1);

      if (kind === "delete") {
        files.push({ kind, path: target });
      } else if (kind === "add") {
        files.push({
          kind,
          path: target,
          added: body.filter((entry) => entry.startsWith("+")),
        });
      } else {
        files.push({ kind, path: target, hunks: parseUpdateBody(body) });
      }

      index = next;
      continue;
    }

    index++;
  }

  if (files.length === 0) {
    fail("the patch names no files");
  }

  return files;
}

/** The lines a file should hold afterwards, or a named failure to locate one. */
export function applyHunks(
  filePath: string,
  original: string[],
  hunks: PatchHunk[],
): string[] {
  let result = [...original];

  for (const hunk of hunks) {
    if (hunk.remove.length === 0) {
      if (hunk.context === undefined) {
        result = [...result, ...hunk.add];
        continue;
      }

      const contextMatches = result
        .map((line, index) =>
          line.includes(hunk.context as string) ? index : -1,
        )
        .filter((index) => index !== -1);
      if (contextMatches.length === 0) {
        hunkFailure(
          filePath,
          result,
          hunk.context,
          `${filePath}: no line matches the context '${hunk.context}' - nothing was changed in this file`,
        );
      }
      // Inserting after the first of several context matches would put the
      // new lines in a place the patch never named. Ambiguity is a failure
      // the writer can fix with a longer context, so it is reported with the
      // candidate lines instead of guessed at.
      if (contextMatches.length > 1) {
        hunkFailure(
          filePath,
          result,
          hunk.context,
          `${filePath}: the context '${hunk.context}' matches ${contextMatches.length} lines (${contextMatches
            .slice(0, 10)
            .map((index) => index + 1)
            .join(
              ", ",
            )}), so where to insert is ambiguous - nothing was changed in this file. Quote a longer, unique context line.`,
        );
      }
      result.splice(contextMatches[0] + 1, 0, ...hunk.add);
      continue;
    }

    const matches = findSequences(result, hunk.remove);
    if (matches.length === 0) {
      hunkFailure(
        filePath,
        result,
        hunk.remove[0],
        `${filePath}: the lines to remove were not found, starting at '${hunk.remove[0]}' - nothing was changed in this file`,
      );
    }
    if (matches.length > 1) {
      hunkFailure(
        filePath,
        result,
        hunk.remove[0],
        `${filePath}: the lines to remove match ${matches.length} places (starting at lines ${matches
          .slice(0, 10)
          .map((index) => index + 1)
          .join(
            ", ",
          )}), so which one to replace is ambiguous - nothing was changed in this file. Include more surrounding lines in the hunk to make it unique.`,
      );
    }
    result.splice(matches[0], hunk.remove.length, ...hunk.add);
  }

  return result;
}

function findSequences(haystack: string[], needle: string[]): number[] {
  const matches: number[] = [];
  for (let start = 0; start + needle.length <= haystack.length; start++) {
    if (needle.every((line, offset) => haystack[start + offset] === line)) {
      matches.push(start);
    }
  }
  return matches;
}

function describe(files: PatchedFile[]): string {
  return files.map((file) => `${file.kind} ${file.path}`).join(", ");
}

/**
 * Every destination has to be nameable before anything is written: the approval
 * the user gives is for the paths listed in the preview, and a path that escapes
 * the workspace is refused rather than asked about twice.
 */
function checkedTargets(files: PatchedFile[]): string[] {
  return files.map((file) => {
    // The resolution itself is anchored to a workspace root; the follow-up check
    // keeps the symlink rule: a link inside the workspace pointing out is out.
    const resolved = resolveWithinWorkspace(file.path);
    if (!resolved || !isWithinWorkspace(resolved)) {
      throw new Error(t("tools.patchOutsideWorkspace", { path: file.path }));
    }
    return resolved;
  });
}

/** Compute the whole patch first, so a failure halfway leaves no file written. */
interface PlannedWrite {
  kind: PatchedFile["kind"];
  path: string;
  content?: string;
  addedLines: number;
  removedLines: number;
}

async function planWrites(files: PatchedFile[]): Promise<PlannedWrite[]> {
  const planned: PlannedWrite[] = [];

  for (const file of files) {
    const resolved = resolveWithinWorkspace(file.path);
    if (!resolved) {
      fail(`${file.path}: is outside the workspace`);
    }

    if (file.kind === "delete") {
      if (!fs.existsSync(resolved)) {
        fail(`${file.path}: there is no file to delete`);
      }
      const existing = await readWorkspaceTextFileIfExists(resolved);
      planned.push({
        kind: "delete",
        path: resolved,
        addedLines: 0,
        removedLines: existing ? existing.content.split("\n").length : 0,
      });
      continue;
    }

    if (file.kind === "add") {
      // The editor's unsaved buffer counts as existing even when the file was
      // never saved, because the client write would overwrite that buffer.
      if (await readWorkspaceTextFileIfExists(resolved)) {
        fail(
          `${file.path}: already exists, so an Add File section would overwrite it`,
        );
      }
      planned.push({
        kind: "add",
        path: resolved,
        content:
          (file.added ?? []).map((line) => line.slice(1)).join("\n") + "\n",
        addedLines: (file.added ?? []).length,
        removedLines: 0,
      });
      continue;
    }

    const read = await readWorkspaceTextFileIfExists(resolved);
    if (!read) {
      fail(
        `${file.path}: does not exist, so an Update File section has nothing to change`,
      );
    }
    const current = read.content.split("\n");

    planned.push({
      kind: "update",
      path: resolved,
      content: applyHunks(file.path, current, file.hunks ?? []).join("\n"),
      addedLines: (file.hunks ?? []).reduce(
        (total, hunk) => total + hunk.add.length,
        0,
      ),
      removedLines: (file.hunks ?? []).reduce(
        (total, hunk) => total + hunk.remove.length,
        0,
      ),
    });
  }

  return planned;
}

export const applyPatchTool: Tool = {
  name: "ApplyPatch",
  displayName: "Apply Patch",
  description: `Apply a patch that changes several files in one step, in the shape git apply reads. One call covers the whole change and is approved once, and nothing is written unless every file and every hunk can be applied.

*** Begin Patch
*** Add File: src/new.ts
+export const value = 1;
*** Update File: src/old.ts
@@ const legacy = 0;
-const legacy = 0;
+const legacy = 1;
*** Delete File: src/gone.ts
*** End Patch

A '@@' line names surrounding context. Lines starting with '-' must be found in the file and are replaced by the '+' lines that follow them; '+' lines with no '-' lines are inserted after the context, or appended when there is none. A hunk must match exactly once: lines to remove (or an insertion context) that match several places fail with the candidate line numbers rather than applying to the first. When a hunk cannot be located the result names it, includes the current context and no file is touched. Paths stay inside the workspace, an Add never overwrites, and approved hunks are replayed against the current file contents.`,
  parameters: {
    type: "object",
    required: ["patch"],
    properties: {
      patch: {
        type: "string",
        description:
          "The whole patch, from '*** Begin Patch' to '*** End Patch'",
      },
    },
  },
  readonly: false,
  isBuiltIn: true,
  interruptible: "never",
  preprocess: async (args) => {
    const raw = typeof args?.patch === "string" ? args.patch : "";
    let files: PatchedFile[];
    try {
      files = parseApplyPatch(raw);
      checkedTargets(files);
    } catch (error) {
      throw new Error(
        formatToolError({
          what: t("tools.couldNotReadPatch", {
            message: error instanceof Error ? error.message : String(error),
          }),
          why: "the patch is checked whole before approval, so a malformed or out-of-workspace section refuses the call rather than half of it",
          nextStep:
            "fix the section named above - paths inside the workspace, one '*** Add/Update/Delete File:' section per file - and resend the whole patch",
        }),
      );
    }

    return {
      args: { patch: raw },
      preview: [
        {
          type: "text",
          content: `Will apply a patch to ${files.length} file${files.length === 1 ? "" : "s"}: ${describe(files)}`,
        },
      ],
    };
  },
  run: async (args: { patch: string }): Promise<string> => {
    let planned: PlannedWrite[];
    try {
      const files = parseApplyPatch(args.patch);
      checkedTargets(files);

      // Planned before written: a patch that fails on its third file leaves the
      // first two alone, which is the promise the description makes.
      planned = await planWrites(files);
    } catch (error) {
      throw new Error(
        formatToolError({
          what: "the patch was not applied; no file was changed",
          why: error instanceof Error ? error.message : String(error),
          nextStep:
            "read the file(s) named above as they are now, then send a fresh patch against that content",
        }),
      );
    }

    const done: string[] = [];
    for (const entry of planned) {
      if (entry.kind === "delete") {
        // ACP's file service has read and write only, so a delete can only be
        // applied to disk.
        snapshotBeforeWrite(entry.path);
        fs.rmSync(entry.path);
        markFileAsSeen(entry.path);
        scheduleFileRefresh(entry.path);
        done.push(`deleted ${entry.path} (-${entry.removedLines} lines)`);
        continue;
      }

      snapshotBeforeWrite(entry.path);
      await writeWorkspaceTextFile(entry.path, entry.content ?? "", {
        createParent: true,
      });
      markFileAsSeen(entry.path);
      scheduleFileRefresh(entry.path);
      done.push(
        `${entry.kind === "add" ? "created" : "updated"} ${entry.path} (+${entry.addedLines} -${entry.removedLines} lines)`,
      );
    }

    return `Patch applied:\n${done.map((line) => `- ${line}`).join("\n")}`;
  },
};
