/**
 * Pure helpers that turn a language-server diagnostic into the context TNT
 * carries in the chat composer. Kept free of the VS Code API so the prompt
 * format and the marker-argument normalisation can be unit tested directly.
 */

export type DiagnosticSeverityName = "error" | "warning" | "info" | "hint";
export type DiagnosticMode = "fix" | "add";

export interface PositionLike {
  line: number;
  character: number;
}

export interface RangeLike {
  start: PositionLike;
  end: PositionLike;
}

export interface DiagnosticLike {
  message: string;
  range: RangeLike;
  severity?: number;
  source?: string;
  code?: unknown;
}

export interface NormalizedDiagnostic {
  message: string;
  range: RangeLike;
  severity: DiagnosticSeverityName;
  source?: string;
  code?: string;
}

export interface DiagnosticContext {
  /** Document URI string; the composer chip points back at this file. */
  uri: string;
  /** Workspace-relative path shown to the model, or the absolute path. */
  filePath: string;
  /** Every diagnostic bundled in this prompt, usually exactly one. */
  diagnostics: NormalizedDiagnostic[];
  /** Combined 0-based range of the diagnostics. */
  range: RangeLike;
  /** 0-based range of the source snippet attached as the composer chip. */
  snippetRange: RangeLike;
  /** Source lines around the diagnostics, attached as the composer chip. */
  snippet: string;
}

export interface ExtractedDiagnosticTarget {
  uri?: string;
  filePath?: string;
  diagnostic: DiagnosticLike;
}

const SEVERITY_NAMES: DiagnosticSeverityName[] = [
  "error",
  "warning",
  "info",
  "hint",
];

export function severityName(
  severity: number | undefined,
): DiagnosticSeverityName {
  return SEVERITY_NAMES[severity ?? 0] ?? "error";
}

export function formatDiagnosticCode(code: unknown): string | undefined {
  if (typeof code === "string" || typeof code === "number") {
    return String(code);
  }
  if (code && typeof code === "object" && "value" in code) {
    const value = (code as { value?: unknown }).value;
    if (typeof value === "string" || typeof value === "number") {
      return String(value);
    }
  }
  return undefined;
}

export function normalizeDiagnostic(
  diagnostic: DiagnosticLike,
): NormalizedDiagnostic {
  return {
    message: diagnostic.message,
    range: normalizeRange(diagnostic.range)!,
    severity: severityName(diagnostic.severity),
    source: diagnostic.source,
    code: formatDiagnosticCode(diagnostic.code),
  };
}

export function normalizeRange(range: unknown): RangeLike | undefined {
  if (!range || typeof range !== "object") return undefined;
  const candidate = range as Record<string, unknown>;
  const start = candidate.start as Record<string, unknown> | undefined;
  const end = candidate.end as Record<string, unknown> | undefined;
  if (
    start &&
    end &&
    typeof start.line === "number" &&
    typeof start.character === "number" &&
    typeof end.line === "number" &&
    typeof end.character === "number"
  ) {
    return {
      start: { line: start.line, character: start.character },
      end: { line: end.line, character: end.character },
    };
  }
  if (typeof candidate.startLineNumber === "number") {
    const startLine = candidate.startLineNumber;
    const startColumn =
      typeof candidate.startColumn === "number" ? candidate.startColumn : 1;
    const endLine =
      typeof candidate.endLineNumber === "number"
        ? candidate.endLineNumber
        : startLine;
    const endColumn =
      typeof candidate.endColumn === "number"
        ? candidate.endColumn
        : startColumn;
    return {
      start: {
        line: Math.max(0, startLine - 1),
        character: Math.max(0, startColumn - 1),
      },
      end: {
        line: Math.max(0, endLine - 1),
        character: Math.max(0, endColumn - 1),
      },
    };
  }
  return undefined;
}

export function combineRanges(ranges: RangeLike[]): RangeLike {
  const first = ranges[0] ?? {
    start: { line: 0, character: 0 },
    end: { line: 0, character: 0 },
  };
  let start = { ...first.start };
  let end = { ...first.end };
  for (const range of ranges) {
    if (
      range.start.line < start.line ||
      (range.start.line === start.line &&
        range.start.character < start.character)
    ) {
      start = { ...range.start };
    }
    if (
      range.end.line > end.line ||
      (range.end.line === end.line && range.end.character > end.character)
    ) {
      end = { ...range.end };
    }
  }
  return { start, end };
}

function formatLocation(filePath: string, range: RangeLike): string {
  return `${filePath}:${range.start.line + 1}:${range.start.character + 1}`;
}

export function formatDiagnosticPrompt(
  context: DiagnosticContext,
  mode: DiagnosticMode,
): string {
  const noun = context.diagnostics.length === 1 ? "problem" : "problems";
  const heading =
    mode === "fix"
      ? `Fix the following ${noun} in ${context.filePath}:`
      : `Address the following ${noun} in ${context.filePath}:`;
  const lines = context.diagnostics.map((diagnostic) => {
    const source = diagnostic.source
      ? diagnostic.code
        ? ` [${diagnostic.source}(${diagnostic.code})]`
        : ` [${diagnostic.source}]`
      : diagnostic.code
        ? ` [${diagnostic.code}]`
        : "";
    return `${formatLocation(context.filePath, diagnostic.range)} ${diagnostic.severity}${source}: ${diagnostic.message}`;
  });
  return [heading, "", ...lines].join("\n");
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return !!value && typeof value === "object";
}

function uriInfo(value: unknown): { uri?: string; filePath?: string } {
  if (typeof value === "string") {
    return {
      uri: value.includes("://") ? value : undefined,
      filePath: value.includes("://") ? undefined : value,
    };
  }
  if (!isRecord(value)) return {};
  const fsPath =
    typeof value.fsPath === "string"
      ? value.fsPath
      : typeof value.filePath === "string"
        ? value.filePath
        : undefined;
  const scheme = typeof value.scheme === "string" ? value.scheme : undefined;
  let uri: string | undefined;
  if (typeof value.toString === "function" && scheme) {
    try {
      uri = String(value.toString());
    } catch {
      uri = undefined;
    }
  }
  if (!uri && typeof value.path === "string" && scheme) {
    uri = `${scheme}://${value.path}`;
  }
  return { uri, filePath: fsPath };
}

function diagnosticFromValue(value: unknown): DiagnosticLike | undefined {
  if (!isRecord(value) || typeof value.message !== "string") return undefined;
  const range = normalizeRange(value.range ?? value);
  if (!range) return undefined;
  return {
    message: value.message,
    range,
    severity: typeof value.severity === "number" ? value.severity : undefined,
    source: typeof value.source === "string" ? value.source : undefined,
    code: value.code,
  };
}

/**
 * Pull diagnostics out of the argument VS Code hands to a context-menu
 * command. Known shapes: a Problems-panel marker element
 * (`{ resource, marker }`), a `{ uri, diagnostic }` pair, or a bare
 * diagnostic carrying its own range.
 */
export function extractDiagnosticTargets(
  arg: unknown,
): ExtractedDiagnosticTarget[] {
  const targets: ExtractedDiagnosticTarget[] = [];

  const visit = (
    value: unknown,
    inherited?: { uri?: string; filePath?: string },
  ) => {
    if (Array.isArray(value)) {
      for (const item of value) visit(item, inherited);
      return;
    }
    if (!isRecord(value)) return;

    const ownUri = uriInfo(value);
    const resourceInfo =
      value.resource !== undefined ? uriInfo(value.resource) : {};
    const uri = ownUri.uri ?? resourceInfo.uri ?? inherited?.uri;
    const filePath =
      ownUri.filePath ?? resourceInfo.filePath ?? inherited?.filePath;
    const context = { uri, filePath };

    if (isRecord(value.marker)) {
      const resource = uriInfo(value.resource ?? value.uri);
      visit(value.marker, {
        uri: resource.uri ?? uri,
        filePath: resource.filePath ?? filePath,
      });
      return;
    }
    if (isRecord(value.diagnostic)) {
      const resource = uriInfo(value.resource ?? value.uri);
      visit(value.diagnostic, {
        uri: resource.uri ?? uri,
        filePath: resource.filePath ?? filePath,
      });
      return;
    }

    const diagnostic = diagnosticFromValue(value);
    if (diagnostic) {
      targets.push({ ...context, diagnostic });
    }
  };

  visit(arg);
  return targets;
}
