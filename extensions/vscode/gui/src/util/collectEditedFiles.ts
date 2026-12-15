import { ChatHistoryItem, ToolCallState } from "core";
import { BuiltInToolNames } from "core/tools/builtIn";
import { diffLines } from "diff";

export interface EditedFile {
  path: string;
  added: number;
  removed: number;
  diff: { type: "added" | "removed" | "same"; line: string }[];
}

function countLines(value: string): number {
  if (!value) {
    return 0;
  }
  const lines = value.split("\n");
  return lines[lines.length - 1] === "" ? lines.length - 1 : lines.length;
}

function diffStats(
  oldText: string,
  newText: string,
): { added: number; removed: number; diff: EditedFile["diff"] } {
  let added = 0;
  let removed = 0;
  const diff: EditedFile["diff"] = [];

  for (const part of diffLines(oldText, newText)) {
    const lines = part.value.split("\n");
    const lineCount =
      lines[lines.length - 1] === "" ? lines.length - 1 : lines.length;

    if (part.added) {
      added += lineCount;
      for (const line of lines.slice(0, lineCount)) {
        diff.push({ type: "added", line });
      }
    } else if (part.removed) {
      removed += lineCount;
      for (const line of lines.slice(0, lineCount)) {
        diff.push({ type: "removed", line });
      }
    } else {
      for (const line of lines.slice(0, lineCount)) {
        diff.push({ type: "same", line });
      }
    }
  }

  return { added, removed, diff };
}

function editsFromToolCall(
  toolCallState: ToolCallState,
): {
  path: string;
  added: number;
  removed: number;
  diff: EditedFile["diff"];
}[] {
  const name = toolCallState.toolCall.function?.name;
  const args = toolCallState.parsedArgs;
  if (!args || typeof args !== "object") {
    return [];
  }

  if (name === BuiltInToolNames.CreateNewFile) {
    if (typeof args.filepath !== "string") {
      return [];
    }
    const added = countLines(args.contents ?? "");
    return [
      {
        path: args.filepath,
        added,
        removed: 0,
        diff: String(args.contents ?? "")
          .split("\n")
          .slice(0, added)
          .map((line: string) => ({ type: "added" as const, line })),
      },
    ];
  }

  let pairs: { old_string?: string; new_string?: string }[] = [];
  if (
    name === BuiltInToolNames.SingleFindAndReplace &&
    typeof args.old_string === "string" &&
    typeof args.new_string === "string"
  ) {
    pairs = [{ old_string: args.old_string, new_string: args.new_string }];
  } else if (name === BuiltInToolNames.MultiEdit && Array.isArray(args.edits)) {
    pairs = args.edits;
  }

  if (!pairs.length || typeof args.filepath !== "string") {
    return [];
  }

  let added = 0;
  let removed = 0;
  const diff: EditedFile["diff"] = [];
  for (const pair of pairs) {
    if (
      typeof pair.old_string !== "string" ||
      typeof pair.new_string !== "string"
    ) {
      continue;
    }
    const stats = diffStats(pair.old_string, pair.new_string);
    added += stats.added;
    removed += stats.removed;
    diff.push(...stats.diff);
  }

  return [{ path: args.filepath, added, removed, diff }];
}

function addEditedFile(
  byPath: Map<string, EditedFile>,
  toolCallState: ToolCallState,
): void {
  if (toolCallState.status !== "done") {
    return;
  }
  for (const edit of editsFromToolCall(toolCallState)) {
    const existing = byPath.get(edit.path);
    if (existing) {
      existing.added += edit.added;
      existing.removed += edit.removed;
      existing.diff.push(...edit.diff);
    } else {
      byPath.set(edit.path, { ...edit });
    }
  }
}

export function collectEditedFilesFromStates(
  toolCallStates: ToolCallState[] | undefined,
): EditedFile[] {
  const byPath = new Map<string, EditedFile>();
  for (const toolCallState of toolCallStates ?? []) {
    addEditedFile(byPath, toolCallState);
  }
  return Array.from(byPath.values());
}

export function collectEditedFiles(history: ChatHistoryItem[]): EditedFile[] {
  const byPath = new Map<string, EditedFile>();

  for (const item of history) {
    for (const toolCallState of item.toolCallStates ?? []) {
      addEditedFile(byPath, toolCallState);
    }
  }

  return Array.from(byPath.values());
}

export function editedFileTotals(files: EditedFile[]): {
  added: number;
  removed: number;
} {
  return files.reduce(
    (totals, file) => ({
      added: totals.added + file.added,
      removed: totals.removed + file.removed,
    }),
    { added: 0, removed: 0 },
  );
}
