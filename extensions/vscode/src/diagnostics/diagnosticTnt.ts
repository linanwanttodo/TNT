/**
 * VS Code glue for sending a diagnostic to TNT from the Problems panel or
 * the editor lightbulb. The composer payload is the same `highlightedCode`
 * request the editor "Add to Chat" flow uses: a source-snippet chip followed
 * by the diagnostic summary, optionally sent right away for "Fix with TNT".
 */

import type { HighlightedCodePayload } from "core";
import * as vscode from "vscode";

import {
  combineRanges,
  extractDiagnosticTargets,
  formatDiagnosticPrompt,
  normalizeDiagnostic,
  normalizeRange,
  type DiagnosticContext,
  type DiagnosticLike,
  type DiagnosticMode,
  type ExtractedDiagnosticTarget,
  type RangeLike,
} from "./diagnosticContext";

import type { VsCodeWebviewProtocol } from "../webviewProtocol";

export const FIX_WITH_TNT_COMMAND = "tnt.fixWithTnt";
export const ADD_TO_TNT_COMMAND = "tnt.addToTnt";

const CONTEXT_LINES = 2;

export interface DiagnosticActionHost {
  focus: () => void;
  isReady: () => boolean;
  waitReady: () => Promise<boolean>;
  request: (payload: HighlightedCodePayload) => Promise<unknown>;
}

interface DiagnosticWebviewHost {
  isReady: boolean;
  webviewProtocol?: VsCodeWebviewProtocol;
}

export function createDiagnosticActionHost(
  sidebar: DiagnosticWebviewHost,
  focus: () => void,
  waitReady: () => Promise<boolean>,
): DiagnosticActionHost {
  return {
    focus,
    isReady: () => sidebar.isReady,
    waitReady,
    request: (payload) =>
      sidebar.webviewProtocol
        ? sidebar.webviewProtocol.request("highlightedCode", payload, false)
        : Promise.resolve(undefined),
  };
}

function toRangeLike(range: unknown): RangeLike {
  return (
    normalizeRange(range) ?? {
      start: { line: 0, character: 0 },
      end: { line: 0, character: 0 },
    }
  );
}

function overlaps(a: RangeLike, b: RangeLike): boolean {
  const aAfterBStart =
    a.end.line > b.start.line ||
    (a.end.line === b.start.line && a.end.character >= b.start.character);
  const aBeforeBEnd =
    a.start.line < b.end.line ||
    (a.start.line === b.end.line && a.start.character <= b.end.character);
  return aAfterBStart && aBeforeBEnd;
}

function diagnosticToLike(diagnostic: vscode.Diagnostic): DiagnosticLike {
  return {
    message: diagnostic.message,
    range: toRangeLike(diagnostic.range),
    severity: diagnostic.severity,
    source: diagnostic.source,
    code: diagnostic.code,
  };
}

/**
 * Diagnostics that cover the current editor line (or selection). Used when
 * the lightbulb executes one of our code actions, which carry no arguments.
 */
export function collectEditorDiagnosticTargets(
  editor: vscode.TextEditor | undefined = vscode.window.activeTextEditor,
): ExtractedDiagnosticTarget[] {
  if (!editor) return [];
  const selection = editor.selection;
  const targetRange = selection.isEmpty
    ? toRangeLike(editor.document.lineAt(selection.active.line).range)
    : toRangeLike(selection);
  const uri = editor.document.uri;
  return vscode.languages
    .getDiagnostics(uri)
    .filter((diagnostic) =>
      overlaps(toRangeLike(diagnostic.range), targetRange),
    )
    .map((diagnostic) => ({
      uri: uri.toString(),
      filePath: uri.fsPath,
      diagnostic: diagnosticToLike(diagnostic),
    }));
}

/**
 * Resolve what a command invocation refers to: a marker argument from a
 * context menu when present and usable, otherwise the diagnostics at the
 * active editor selection.
 */
export function collectDiagnosticTargets(
  arg: unknown,
): ExtractedDiagnosticTarget[] {
  const extracted = extractDiagnosticTargets(arg);
  if (extracted.length > 0) {
    const withLocation = extracted.filter(
      (target) => target.uri || target.filePath,
    );
    if (withLocation.length > 0) {
      return withLocation;
    }
    const editor = vscode.window.activeTextEditor;
    if (editor) {
      const uri = editor.document.uri;
      return extracted.map((target) => ({
        ...target,
        uri: uri.toString(),
        filePath: uri.fsPath,
      }));
    }
  }
  return collectEditorDiagnosticTargets();
}

export function buildDiagnosticContext(
  uri: vscode.Uri,
  document: vscode.TextDocument,
  targets: ExtractedDiagnosticTarget[],
): DiagnosticContext {
  const diagnostics = targets.map((target) =>
    normalizeDiagnostic(target.diagnostic),
  );
  const range = combineRanges(
    diagnostics.map((diagnostic) => diagnostic.range),
  );
  const lastLine = Math.max(0, document.lineCount - 1);
  const startLine = Math.max(0, range.start.line - CONTEXT_LINES);
  const endLine = Math.min(lastLine, range.end.line + CONTEXT_LINES);
  const snippetRange: RangeLike = {
    start: { line: startLine, character: 0 },
    end: { line: endLine, character: document.lineAt(endLine).text.length },
  };
  const snippetRangeObject = new vscode.Range(
    snippetRange.start.line,
    snippetRange.start.character,
    snippetRange.end.line,
    snippetRange.end.character,
  );
  let filePath = uri.fsPath || uri.path;
  try {
    if (typeof vscode.workspace.asRelativePath === "function") {
      filePath = vscode.workspace.asRelativePath(uri, false) || filePath;
    }
  } catch {
    // Keep the absolute path when the workspace API rejects the URI.
  }
  return {
    uri: uri.toString(),
    filePath,
    diagnostics,
    range,
    snippetRange,
    snippet: document.getText(snippetRangeObject),
  };
}

async function resolveTargets(targets: ExtractedDiagnosticTarget[]): Promise<
  Array<{
    uri: vscode.Uri;
    document: vscode.TextDocument;
    targets: ExtractedDiagnosticTarget[];
  }>
> {
  const grouped = new Map<
    string,
    { uri: vscode.Uri; targets: ExtractedDiagnosticTarget[] }
  >();
  for (const target of targets) {
    let uri: vscode.Uri;
    try {
      uri = target.uri
        ? vscode.Uri.parse(target.uri)
        : vscode.Uri.file(target.filePath!);
    } catch {
      continue;
    }
    const key = uri.toString();
    const group = grouped.get(key);
    if (group) {
      group.targets.push(target);
    } else {
      grouped.set(key, { uri, targets: [target] });
    }
  }

  const resolved: Array<{
    uri: vscode.Uri;
    document: vscode.TextDocument;
    targets: ExtractedDiagnosticTarget[];
  }> = [];
  for (const group of grouped.values()) {
    try {
      const document = await vscode.workspace.openTextDocument(group.uri);
      resolved.push({ ...group, document });
    } catch {
      // A diagnostic for a closed or deleted file cannot carry a snippet.
    }
  }
  return resolved;
}

/**
 * Send every resolved diagnostic as a composer insertion. Returns false when
 * there is nothing to send or the TNT pane never became ready.
 */
export async function sendDiagnosticsToTnt(
  mode: DiagnosticMode,
  arg: unknown,
  host: DiagnosticActionHost,
): Promise<boolean> {
  const targets = collectDiagnosticTargets(arg);
  if (targets.length === 0) return false;

  const groups = await resolveTargets(targets);
  if (groups.length === 0) return false;

  host.focus();
  if (!host.isReady()) {
    const ready = await host.waitReady();
    if (!ready) return false;
  }

  for (const group of groups) {
    const context = buildDiagnosticContext(
      group.uri,
      group.document,
      group.targets,
    );
    await host.request({
      rangeInFileWithContents: {
        filepath: context.uri,
        contents: context.snippet,
        range: context.snippetRange,
      },
      prompt: formatDiagnosticPrompt(context, mode),
      shouldRun: mode === "fix",
    });
  }
  return true;
}

export function diagnosticCodeActions(
  diagnostics: readonly vscode.Diagnostic[],
): vscode.CodeAction[] {
  if (diagnostics.length === 0) return [];
  const fix = new vscode.CodeAction(
    "Fix with TNT",
    vscode.CodeActionKind.QuickFix,
  );
  fix.isPreferred = true;
  fix.command = {
    command: FIX_WITH_TNT_COMMAND,
    title: "Fix with TNT",
  };
  const add = new vscode.CodeAction(
    "Add to TNT",
    vscode.CodeActionKind.QuickFix,
  );
  add.command = {
    command: ADD_TO_TNT_COMMAND,
    title: "Add to TNT",
  };
  return [fix, add];
}

export function registerDiagnosticCodeActions(
  context: vscode.ExtensionContext,
): void {
  const provider: vscode.CodeActionProvider = {
    provideCodeActions(document, range, codeActionContext) {
      const requested = toRangeLike(range);
      const fromContext = codeActionContext.diagnostics.filter((diagnostic) =>
        overlaps(toRangeLike(diagnostic.range), requested),
      );
      const diagnostics =
        fromContext.length > 0
          ? fromContext
          : vscode.languages
              .getDiagnostics(document.uri)
              .filter((diagnostic) =>
                overlaps(toRangeLike(diagnostic.range), requested),
              );
      return diagnosticCodeActions(diagnostics);
    },
  };
  context.subscriptions.push(
    vscode.languages.registerCodeActionsProvider("*", provider, {
      providedCodeActionKinds: [vscode.CodeActionKind.QuickFix],
    }),
  );
}
