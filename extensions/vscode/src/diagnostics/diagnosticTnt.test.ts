import type { HighlightedCodePayload } from "core";
import * as vscode from "vscode";
import { beforeEach, describe, expect, it, vi } from "vitest";

import {
  ADD_TO_TNT_COMMAND,
  FIX_WITH_TNT_COMMAND,
  collectEditorDiagnosticTargets,
  registerDiagnosticCodeActions,
  sendDiagnosticsToTnt,
  type DiagnosticActionHost,
} from "./diagnosticTnt";

const mockState = vi.hoisted(() => ({
  activeTextEditor: undefined as any,
  registeredProvider: undefined as any,
  diagnostics: new Map<string, any[]>(),
  documents: new Map<string, any>(),
  showInformationMessage: vi.fn(),
}));

vi.mock("vscode", () => {
  class Range {
    start: { line: number; character: number };
    end: { line: number; character: number };
    constructor(a: number, b: number, c: number, d: number) {
      this.start = { line: a, character: b };
      this.end = { line: c, character: d };
    }
  }
  class CodeAction {
    isPreferred = false;
    command: any;
    constructor(
      public title: string,
      public kind?: string,
    ) {}
  }
  const makeUri = (uri: string) => {
    const fsPath = uri.startsWith("file://")
      ? uri.slice("file://".length)
      : uri;
    return {
      scheme: "file",
      path: fsPath,
      fsPath,
      toString: () => uri,
    };
  };
  return {
    Range,
    CodeAction,
    CodeActionKind: { QuickFix: "quickfix" },
    Uri: {
      parse: vi.fn((value: string) => makeUri(value)),
      file: vi.fn((value: string) => makeUri(`file://${value}`)),
    },
    window: {
      get activeTextEditor() {
        return mockState.activeTextEditor;
      },
      showInformationMessage: mockState.showInformationMessage,
    },
    languages: {
      getDiagnostics: vi.fn(
        (uri: any) => mockState.diagnostics.get(uri.toString()) ?? [],
      ),
      registerCodeActionsProvider: vi.fn(
        (_selector: any, provider: any, _options: any) => {
          mockState.registeredProvider = provider;
          return { dispose: vi.fn() };
        },
      ),
    },
    workspace: {
      openTextDocument: vi.fn(async (uri: any) => {
        const key = typeof uri === "string" ? uri : uri.toString();
        const document = mockState.documents.get(key);
        if (!document) throw new Error(`missing document ${key}`);
        return document;
      }),
      asRelativePath: vi.fn((uri: any) => uri.fsPath.replace("/repo/", "")),
    },
  };
});

function makeDocument(uri: any, text: string) {
  const lines = text.split("\n");
  return {
    uri,
    lineCount: lines.length,
    lineAt: (line: number) => ({
      text: lines[line],
      range: new vscode.Range(line, 0, line, lines[line].length),
    }),
    getText: (range: any) => {
      if (range.start.line === range.end.line) {
        return lines[range.start.line].slice(
          range.start.character,
          range.end.character,
        );
      }
      const out = [lines[range.start.line].slice(range.start.character)];
      for (let line = range.start.line + 1; line < range.end.line; line++) {
        out.push(lines[line]);
      }
      out.push(lines[range.end.line].slice(0, range.end.character));
      return out.join("\n");
    },
  };
}

function makeEditor(document: any, line: number, character = 0) {
  return {
    document,
    selection: {
      isEmpty: true,
      active: { line, character },
      start: { line, character },
      end: { line, character },
    },
  };
}

function makeHost() {
  const requests: HighlightedCodePayload[] = [];
  const host: DiagnosticActionHost = {
    focus: vi.fn(),
    isReady: () => true,
    waitReady: async () => true,
    request: async (payload) => {
      requests.push(payload);
    },
  };
  return { host, requests };
}

const uri = {
  scheme: "file",
  path: "/repo/src/app.ts",
  fsPath: "/repo/src/app.ts",
  toString: () => "file:///repo/src/app.ts",
};
const sampleText = [
  "line one",
  "line two",
  "const x = foo();",
  "line four",
  "line five",
].join("\n");

function seedEditor() {
  const document = makeDocument(uri, sampleText);
  mockState.documents.set(uri.toString(), document);
  mockState.diagnostics.set(uri.toString(), [
    {
      message: "Cannot find name 'foo'.",
      severity: 0,
      source: "typescript",
      code: 2304,
      range: new vscode.Range(2, 10, 2, 13),
    },
  ]);
  mockState.activeTextEditor = makeEditor(document, 2, 10);
  return document;
}

beforeEach(() => {
  mockState.activeTextEditor = undefined;
  mockState.registeredProvider = undefined;
  mockState.diagnostics.clear();
  mockState.documents.clear();
  mockState.showInformationMessage.mockClear();
  vi.clearAllMocks();
});

describe("diagnosticTnt", () => {
  it("sends the diagnostic and snippet to the composer and runs it in fix mode", async () => {
    seedEditor();
    const { host, requests } = makeHost();

    const sent = await sendDiagnosticsToTnt("fix", undefined, host);

    expect(sent).toBe(true);
    expect(host.focus).toHaveBeenCalled();
    expect(requests).toHaveLength(1);
    const payload = requests[0];
    expect(payload.shouldRun).toBe(true);
    expect(payload.prompt).toContain(
      "Fix the following problem in src/app.ts:",
    );
    expect(payload.prompt).toContain(
      "src/app.ts:3:11 error [typescript(2304)]: Cannot find name 'foo'.",
    );
    expect(payload.rangeInFileWithContents).toEqual({
      filepath: "file:///repo/src/app.ts",
      contents: sampleText,
      range: {
        start: { line: 0, character: 0 },
        end: { line: 4, character: 9 },
      },
    });
  });

  it("inserts into the composer without running in add mode", async () => {
    seedEditor();
    const { host, requests } = makeHost();

    const sent = await sendDiagnosticsToTnt("add", undefined, host);

    expect(sent).toBe(true);
    expect(requests).toHaveLength(1);
    expect(requests[0].shouldRun).toBe(false);
    expect(requests[0].prompt).toContain(
      "Address the following problem in src/app.ts:",
    );
  });

  it("does nothing when the current line has no diagnostics", async () => {
    const document = makeDocument(uri, sampleText);
    mockState.documents.set(uri.toString(), document);
    mockState.diagnostics.set(uri.toString(), []);
    mockState.activeTextEditor = makeEditor(document, 1);
    const { host, requests } = makeHost();

    const sent = await sendDiagnosticsToTnt("fix", undefined, host);

    expect(sent).toBe(false);
    expect(host.focus).not.toHaveBeenCalled();
    expect(requests).toHaveLength(0);
  });

  it("uses a Problems-panel marker argument when one is supplied", async () => {
    const markerUri = {
      scheme: "file",
      path: "/repo/src/other.ts",
      fsPath: "/repo/src/other.ts",
      toString: () => "file:///repo/src/other.ts",
    };
    const markerDocument = makeDocument(markerUri, "const ok = 1;\nbad();\n");
    mockState.documents.set(markerUri.toString(), markerDocument);
    const { host, requests } = makeHost();

    const sent = await sendDiagnosticsToTnt(
      "fix",
      {
        resource: markerUri,
        marker: {
          message: "'bad' is not defined.",
          severity: 0,
          source: "typescript",
          range: {
            startLineNumber: 2,
            startColumn: 1,
            endLineNumber: 2,
            endColumn: 4,
          },
        },
      },
      host,
    );

    expect(sent).toBe(true);
    expect(requests).toHaveLength(1);
    expect(requests[0].prompt).toContain(
      "src/other.ts:2:1 error [typescript]: 'bad' is not defined.",
    );
    expect(requests[0].rangeInFileWithContents.contents).toContain("bad();");
  });

  it("collects diagnostics only for the current editor line", () => {
    seedEditor();
    const targets = collectEditorDiagnosticTargets();
    expect(targets).toHaveLength(1);
    expect(targets[0].diagnostic.message).toBe("Cannot find name 'foo'.");
  });

  it("offers Fix with TNT and Add to TNT code actions for diagnostics", async () => {
    const document = seedEditor();
    registerDiagnosticCodeActions({
      subscriptions: [],
    } as unknown as vscode.ExtensionContext);
    const provider = mockState.registeredProvider;
    expect(provider).toBeDefined();

    const diagnostic = {
      message: "Cannot find name 'foo'.",
      range: new vscode.Range(2, 10, 2, 13),
    };
    const actions = provider.provideCodeActions(
      document,
      new vscode.Range(2, 0, 2, 20),
      { diagnostics: [diagnostic] },
    );

    expect(actions.map((action: any) => action.title)).toEqual([
      "Fix with TNT",
      "Add to TNT",
    ]);
    expect(actions[0].isPreferred).toBe(true);
    expect(actions[0].command).toEqual({
      command: FIX_WITH_TNT_COMMAND,
      title: "Fix with TNT",
    });
    expect(actions[1].command).toEqual({
      command: ADD_TO_TNT_COMMAND,
      title: "Add to TNT",
    });
  });

  it("falls back to document diagnostics when the code action context carries none", () => {
    const document = seedEditor();
    registerDiagnosticCodeActions({
      subscriptions: [],
    } as unknown as vscode.ExtensionContext);
    const actions = mockState.registeredProvider.provideCodeActions(
      document,
      new vscode.Range(2, 0, 2, 20),
      { diagnostics: [] },
    );
    expect(actions).toHaveLength(2);
  });

  it("offers no code actions on a line without diagnostics", () => {
    const document = seedEditor();
    registerDiagnosticCodeActions({
      subscriptions: [],
    } as unknown as vscode.ExtensionContext);
    const actions = mockState.registeredProvider.provideCodeActions(
      document,
      new vscode.Range(0, 0, 0, 5),
      { diagnostics: [] },
    );
    expect(actions).toEqual([]);
  });
});
