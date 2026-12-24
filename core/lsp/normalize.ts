import type {
  LspCallHierarchy,
  LspCallSite,
  LspDocumentSymbol,
  LspLocation,
} from "./manager.js";

const MAX_OUTLINE_SYMBOLS = 200;
const MAX_OUTLINE_DEPTH = 6;

export function flattenDocumentSymbols(answer: unknown[]): LspDocumentSymbol[] {
  const outline: LspDocumentSymbol[] = [];
  const visit = (item: Record<string, any>, depth: number): void => {
    if (outline.length >= MAX_OUTLINE_SYMBOLS || depth > MAX_OUTLINE_DEPTH) {
      return;
    }
    const start =
      item.selectionRange?.start ??
      item.location?.range?.start ??
      item.range?.start;
    outline.push({
      name: String(item.name ?? "unnamed"),
      kind: typeof item.kind === "number" ? item.kind : undefined,
      depth,
      line: oneBased(start?.line),
      character: oneBased(start?.character),
    });
    if (Array.isArray(item.children)) {
      for (const child of item.children) {
        if (child && typeof child === "object") {
          visit(child, depth + 1);
        }
      }
    }
  };
  for (const item of answer) {
    if (item && typeof item === "object") {
      visit(item as Record<string, any>, 0);
    }
  }
  return outline;
}

export function normalizeLocations(answer: unknown): LspLocation[] {
  const items = Array.isArray(answer) ? answer : answer ? [answer] : [];
  const locations: LspLocation[] = [];
  for (const item of items as Array<Record<string, any>>) {
    if (!item || typeof item !== "object") continue;
    if (typeof item.targetUri === "string") {
      locations.push({
        uri: item.targetUri,
        range: item.targetSelectionRange ?? item.targetRange,
      });
    } else if (typeof item.uri === "string") {
      locations.push({ uri: item.uri, range: item.range });
    }
  }
  return locations;
}

function oneBased(value: unknown): number | undefined {
  return typeof value === "number" ? value + 1 : undefined;
}

export function normalizeCallHierarchy(
  item: Record<string, unknown>,
  answer: unknown,
  direction: "incoming" | "outgoing",
): LspCallHierarchy {
  const sites: LspCallSite[] = [];
  if (Array.isArray(answer)) {
    for (const call of answer as Array<Record<string, any>>) {
      if (direction === "incoming") {
        const from = call?.from ?? {};
        const range = Array.isArray(call?.fromRanges)
          ? call.fromRanges[0]?.start
          : undefined;
        sites.push({
          name: String(from.name ?? "unnamed"),
          uri: from.uri,
          line: oneBased(range?.line),
          character: oneBased(range?.character),
        });
      } else {
        const to = call?.to ?? {};
        const start = to.selectionRange?.start ?? to.range?.start;
        sites.push({
          name: String(to.name ?? "unnamed"),
          uri: to.uri,
          line: oneBased(start?.line),
          character: oneBased(start?.character),
        });
      }
    }
  }
  return {
    symbol: String(item.name ?? "symbol"),
    direction,
    sites,
  };
}

export interface LspCompletionItem {
  label: string;
  kind?: number;
  detail?: string;
}

/** CompletionItemKind values, named for the ones worth showing. */
export const COMPLETION_KINDS: Record<number, string> = {
  1: "text",
  2: "method",
  3: "function",
  4: "constructor",
  5: "field",
  6: "variable",
  7: "class",
  8: "interface",
  9: "module",
  10: "property",
  13: "enum",
  14: "keyword",
  15: "snippet",
  21: "constant",
  22: "struct",
};

/** A completion answer is a bare list or a list wrapped with isIncomplete. */
export function normalizeCompletion(answer: unknown): LspCompletionItem[] {
  if (!answer) return [];
  const items = Array.isArray(answer)
    ? answer
    : Array.isArray((answer as { items?: unknown }).items)
      ? (answer as { items: unknown[] }).items
      : [];
  const normalized: LspCompletionItem[] = [];
  for (const item of items) {
    if (!item || typeof item !== "object") continue;
    const entry = item as Record<string, unknown>;
    if (typeof entry.label !== "string") continue;
    normalized.push({
      label: entry.label,
      kind: typeof entry.kind === "number" ? entry.kind : undefined,
      detail: typeof entry.detail === "string" ? entry.detail : undefined,
    });
  }
  return normalized;
}

/** A hover answer is a string, a marked string, or a list of either. */
export function renderHover(answer: unknown): string | null {
  if (!answer || typeof answer !== "object") return null;
  const contents = (answer as { contents?: unknown }).contents;
  if (typeof contents === "string") return contents.trim() || null;
  if (Array.isArray(contents)) {
    const parts = contents
      .map((entry) => renderHover({ contents: entry }))
      .filter((entry): entry is string => Boolean(entry));
    return parts.join("\n") || null;
  }
  if (contents && typeof contents === "object") {
    const value = (contents as { value?: unknown }).value;
    if (typeof value === "string") return value.trim() || null;
  }
  return null;
}
