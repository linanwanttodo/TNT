import type { PatchHunk } from "../../tools/applyPatch.js";

export interface PartialStringField {
  value: string;
  complete: boolean;
  /** True once the opening quote after the colon has arrived. */
  started: boolean;
  endIndex: number;
}

export interface PartialEditOperation {
  oldString?: PartialStringField;
  newString?: PartialStringField;
  replaceAll: boolean;
}

export interface PartialPatchFile {
  kind: "add" | "update" | "delete";
  path: string;
  added: string[];
  hunks: PatchHunk[];
}

export interface PartialEditTarget {
  path: string;
  /** The whole file after this edit, or undefined while it is unusable. */
  content: (original: string) => string | undefined;
}

function isWhitespace(ch: string | undefined): boolean {
  return ch === " " || ch === "\t" || ch === "\n" || ch === "\r";
}

/** Decode a JSON string that starts at the opening quote, tolerating a cut end. */
export function decodeJsonStringPrefix(
  raw: string,
  quoteIndex: number,
): PartialStringField {
  let value = "";
  let index = quoteIndex + 1;
  while (index < raw.length) {
    const ch = raw[index];
    if (ch === '"') {
      return { value, complete: true, started: true, endIndex: index + 1 };
    }
    if (ch === "\\") {
      if (index + 1 >= raw.length) {
        break;
      }
      const escape = raw[index + 1];
      if (escape === "u") {
        if (index + 6 > raw.length) {
          break;
        }
        const hex = raw.slice(index + 2, index + 6);
        if (!/^[0-9a-fA-F]{4}$/.test(hex)) {
          value += "\\u";
          index += 2;
          continue;
        }
        value += String.fromCharCode(parseInt(hex, 16));
        index += 6;
        continue;
      }
      switch (escape) {
        case '"':
          value += '"';
          break;
        case "\\":
          value += "\\";
          break;
        case "/":
          value += "/";
          break;
        case "b":
          value += "\b";
          break;
        case "f":
          value += "\f";
          break;
        case "n":
          value += "\n";
          break;
        case "r":
          value += "\r";
          break;
        case "t":
          value += "\t";
          break;
        default:
          value += escape;
          break;
      }
      index += 2;
      continue;
    }
    value += ch;
    index += 1;
  }
  return { value, complete: false, started: true, endIndex: raw.length };
}

/** Index of the value after `"key":` at any object depth, outside strings. */
function findFieldValueStart(raw: string, key: string): number | undefined {
  let index = 0;
  while (index < raw.length) {
    if (raw[index] !== '"') {
      index += 1;
      continue;
    }
    const token = decodeJsonStringPrefix(raw, index);
    if (!token.complete) {
      return undefined;
    }
    if (token.value === key) {
      let cursor = token.endIndex;
      while (isWhitespace(raw[cursor])) cursor += 1;
      if (raw[cursor] === ":") {
        cursor += 1;
        while (isWhitespace(raw[cursor])) cursor += 1;
        return cursor;
      }
    }
    index = token.endIndex;
  }
  return undefined;
}

export function readJsonStringField(
  raw: string,
  key: string,
): PartialStringField | undefined {
  const valueStart = findFieldValueStart(raw, key);
  if (valueStart === undefined) {
    return undefined;
  }
  if (raw[valueStart] !== '"') {
    return {
      value: "",
      complete: false,
      started: false,
      endIndex: valueStart,
    };
  }
  return decodeJsonStringPrefix(raw, valueStart);
}

export function readJsonBooleanField(
  raw: string,
  key: string,
): boolean | undefined {
  const valueStart = findFieldValueStart(raw, key);
  if (valueStart === undefined) {
    return undefined;
  }
  const rest = raw.slice(valueStart);
  if (rest.startsWith("true")) return true;
  if (rest.startsWith("false")) return false;
  return undefined;
}

function readJsonArrayObjects(
  raw: string,
  afterBracket: number,
): Array<{ text: string; complete: boolean }> {
  const elements: Array<{ text: string; complete: boolean }> = [];
  let index = afterBracket;
  let elementStart = -1;
  let depth = 0;
  let inString = false;
  let escaped = false;
  while (index < raw.length) {
    const ch = raw[index];
    if (inString) {
      if (escaped) escaped = false;
      else if (ch === "\\") escaped = true;
      else if (ch === '"') inString = false;
      index += 1;
      continue;
    }
    if (ch === '"') {
      inString = true;
      index += 1;
      continue;
    }
    if (elementStart === -1) {
      if (ch === "{") {
        elementStart = index;
        depth = 1;
      }
      index += 1;
      continue;
    }
    if (ch === "{" || ch === "[") {
      depth += 1;
    } else if (ch === "}" || ch === "]") {
      depth -= 1;
      if (depth === 0) {
        elements.push({
          text: raw.slice(elementStart, index + 1),
          complete: ch === "}",
        });
        elementStart = -1;
      }
    }
    index += 1;
  }
  if (elementStart !== -1) {
    elements.push({ text: raw.slice(elementStart), complete: false });
  }
  return elements;
}

function parseEditElement(element: {
  text: string;
  complete: boolean;
}): PartialEditOperation | undefined {
  if (element.complete) {
    try {
      const parsed = JSON.parse(element.text) as {
        old_string?: unknown;
        new_string?: unknown;
        replace_all?: unknown;
      };
      const oldString =
        typeof parsed.old_string === "string"
          ? {
              value: parsed.old_string,
              complete: true,
              started: true,
              endIndex: element.text.length,
            }
          : undefined;
      const newString =
        typeof parsed.new_string === "string"
          ? {
              value: parsed.new_string,
              complete: true,
              started: true,
              endIndex: element.text.length,
            }
          : undefined;
      return {
        oldString,
        newString,
        replaceAll: parsed.replace_all === true,
      };
    } catch {
      return undefined;
    }
  }
  return {
    oldString: readJsonStringField(element.text, "old_string"),
    newString: readJsonStringField(element.text, "new_string"),
    replaceAll: readJsonBooleanField(element.text, "replace_all") ?? false,
  };
}

export function parsePartialMultiEdits(raw: string): PartialEditOperation[] {
  const arrayStart = findFieldValueStart(raw, "edits");
  if (arrayStart === undefined || raw[arrayStart] !== "[") {
    return [];
  }
  return readJsonArrayObjects(raw, arrayStart + 1)
    .map(parseEditElement)
    .filter((operation): operation is PartialEditOperation => !!operation);
}

function applyOperation(
  original: string,
  operation: PartialEditOperation,
): string | undefined {
  const oldString = operation.oldString;
  if (!oldString || !oldString.complete || oldString.value === "") {
    return undefined;
  }
  const newString = operation.newString;
  if (!newString || !newString.started) {
    return undefined;
  }
  if (operation.replaceAll) {
    if (!original.includes(oldString.value)) return undefined;
    return original.split(oldString.value).join(newString.value);
  }
  const index = original.indexOf(oldString.value);
  if (index < 0) return undefined;
  return (
    original.slice(0, index) +
    newString.value +
    original.slice(index + oldString.value.length)
  );
}

function splitPatchLines(raw: string): string[] {
  return raw.split("\n");
}

export function parsePartialApplyPatch(raw: string): PartialPatchFile[] {
  const lines = splitPatchLines(raw);
  const files: PartialPatchFile[] = [];
  let current: PartialPatchFile | undefined;
  let currentHunk: PatchHunk | undefined;
  const endsWithNewline = raw.endsWith("\n");

  const flushHunk = () => {
    if (current && currentHunk && current.kind === "update") {
      current.hunks.push(currentHunk);
    }
    currentHunk = undefined;
  };

  for (let index = 0; index < lines.length; index++) {
    const line = lines[index];
    const isPartialLastLine = index === lines.length - 1 && !endsWithNewline;

    const header = /^\*\*\* (Add|Update|Delete) File: (.*)$/.exec(line);
    if (header) {
      if (isPartialLastLine) {
        // The path may still be growing; wait for the newline.
        break;
      }
      flushHunk();
      const kind =
        header[1] === "Add"
          ? "add"
          : header[1] === "Delete"
            ? "delete"
            : "update";
      current = {
        kind,
        path: header[2].trim(),
        added: [],
        hunks: [],
      };
      files.push(current);
      continue;
    }
    if (!current) continue;
    if (line.startsWith("***")) {
      flushHunk();
      current = undefined;
      continue;
    }
    if (current.kind === "add") {
      if (line.startsWith("+")) {
        current.added.push(line.slice(1));
      }
      continue;
    }
    if (current.kind !== "update") {
      continue;
    }
    if (line.startsWith("@@")) {
      flushHunk();
      const context = line.slice(2).trim();
      currentHunk = {
        ...(isPartialLastLine && context === "" ? {} : { context }),
        remove: [],
        add: [],
      };
      continue;
    }
    if (!currentHunk) {
      if (line.startsWith("-") || line.startsWith("+")) {
        currentHunk = { remove: [], add: [] };
      } else {
        continue;
      }
    }
    if (line.startsWith("-")) {
      currentHunk.remove.push(line.slice(1));
      continue;
    }
    if (line.startsWith("+")) {
      currentHunk.add.push(line.slice(1));
      continue;
    }
    if (line.trim() !== "" && currentHunk.context === undefined) {
      currentHunk.context = line;
    }
  }
  flushHunk();
  return files;
}

function applyPartialPatchFile(
  file: PartialPatchFile,
  original: string,
): string | undefined {
  if (file.kind === "add") {
    if (file.added.length === 0) return undefined;
    return `${file.added.join("\n")}\n`;
  }
  if (file.kind !== "update") {
    return undefined;
  }
  if (file.hunks.length === 0) {
    return undefined;
  }
  const lines = original.split("\n");
  const result = [...lines];
  for (const hunk of file.hunks) {
    if (hunk.remove.length === 0) {
      if (hunk.add.length === 0) continue;
      if (hunk.context === undefined) {
        result.push(...hunk.add);
        continue;
      }
      const matches = result
        .map((line, index) =>
          line.includes(hunk.context as string) ? index : -1,
        )
        .filter((index) => index !== -1);
      if (matches.length !== 1) return undefined;
      result.splice(matches[0] + 1, 0, ...hunk.add);
      continue;
    }
    const matches: number[] = [];
    for (let start = 0; start + hunk.remove.length <= result.length; start++) {
      if (
        hunk.remove.every((line, offset) => result[start + offset] === line)
      ) {
        matches.push(start);
      }
    }
    if (matches.length !== 1) return undefined;
    result.splice(matches[0], hunk.remove.length, ...hunk.add);
  }
  return result.join("\n");
}

export const LIVE_EDIT_TOOLS = [
  "Write",
  "Edit",
  "MultiEdit",
  "ApplyPatch",
] as const;

export type LiveEditToolName = (typeof LIVE_EDIT_TOOLS)[number];

export function isLiveEditTool(toolName: string): toolName is LiveEditToolName {
  return (LIVE_EDIT_TOOLS as readonly string[]).includes(toolName);
}

export function extractToolTargets(
  toolName: string,
  argumentsStr: string,
): PartialEditTarget[] {
  if (toolName === "Write") {
    const path = readJsonStringField(argumentsStr, "filepath");
    const content = readJsonStringField(argumentsStr, "content");
    if (!path?.complete || !content?.started) {
      return [];
    }
    return [
      {
        path: path.value,
        content: () => content.value,
      },
    ];
  }

  if (toolName === "Edit") {
    const path =
      readJsonStringField(argumentsStr, "file_path") ??
      readJsonStringField(argumentsStr, "filepath");
    if (!path?.complete) {
      return [];
    }
    const oldString = readJsonStringField(argumentsStr, "old_string");
    const newString = readJsonStringField(argumentsStr, "new_string");
    const replaceAll =
      readJsonBooleanField(argumentsStr, "replace_all") ?? false;
    if (!oldString || !newString) {
      return [];
    }
    return [
      {
        path: path.value,
        content: (original) =>
          applyOperation(original, { oldString, newString, replaceAll }),
      },
    ];
  }

  if (toolName === "MultiEdit") {
    const path =
      readJsonStringField(argumentsStr, "file_path") ??
      readJsonStringField(argumentsStr, "filepath");
    if (!path?.complete) {
      return [];
    }
    const edits = parsePartialMultiEdits(argumentsStr);
    if (edits.length === 0) {
      return [];
    }
    return [
      {
        path: path.value,
        content: (original) => {
          let text = original;
          for (const edit of edits) {
            const next = applyOperation(text, edit);
            if (next === undefined) {
              // A completed edit that cannot apply means the caller's old
              // text is gone; keep the last usable text.
              return text === original && edit.oldString?.complete
                ? undefined
                : text;
            }
            text = next;
          }
          return text;
        },
      },
    ];
  }

  if (toolName === "ApplyPatch") {
    const patch = readJsonStringField(argumentsStr, "patch");
    if (!patch?.started) {
      return [];
    }
    return parsePartialApplyPatch(patch.value)
      .filter((file) => file.kind !== "delete")
      .map((file) => ({
        path: file.path,
        content: (original: string) => applyPartialPatchFile(file, original),
      }));
  }

  return [];
}
