import * as fs from "fs";
import * as os from "os";
import * as path from "path";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import {
  extractToolTargets,
  parsePartialApplyPatch,
  parsePartialMultiEdits,
  readJsonStringField,
} from "core/edit/liveEdit/partialArguments.js";

const mock = vi.hoisted(() => {
  class Position {
    constructor(
      public line: number,
      public character: number,
    ) {}
  }
  class Range {
    start: Position;
    end: Position;
    constructor(
      startOrLine: number | Position,
      characterOrEnd: number | Position,
      endLine?: number,
      endCharacter?: number,
    ) {
      if (typeof startOrLine === "number") {
        this.start = new Position(startOrLine, characterOrEnd as number);
        this.end = new Position(endLine ?? 0, endCharacter ?? 0);
      } else {
        this.start = startOrLine;
        this.end = characterOrEnd as Position;
      }
    }
  }
  class Selection {
    constructor(
      public anchor: Position,
      public active: Position,
    ) {}
  }
  class FakeDocument {
    uri: {
      fsPath: string;
      path: string;
      scheme: string;
      toString: () => string;
    };
    constructor(
      public filePath: string,
      public text: string,
    ) {
      this.uri = {
        fsPath: filePath,
        path: filePath,
        scheme: "file",
        toString: () => `file://${filePath}`,
      };
    }
    getText(): string {
      return this.text;
    }
    get lineCount(): number {
      return this.text.split("\n").length;
    }
    positionAt(offset: number): Position {
      const clamped = Math.max(0, Math.min(offset, this.text.length));
      const before = this.text.slice(0, clamped);
      const lines = before.split("\n");
      return new Position(lines.length - 1, lines[lines.length - 1].length);
    }
    offsetAt(position: Position): number {
      const lines = this.text.split("\n");
      let offset = 0;
      for (let line = 0; line < position.line; line++) {
        offset += (lines[line]?.length ?? 0) + 1;
      }
      return (
        offset + Math.min(position.character, lines[position.line]?.length ?? 0)
      );
    }
    save = async (): Promise<boolean> => true;
  }
  class FakeEditor {
    edits: Array<{ options: any; before: string; after: string }> = [];
    decorations = new Map<any, any[]>();
    selection: any;
    constructor(public document: FakeDocument) {
      this.selection = new Selection(new Position(0, 0), new Position(0, 0));
    }
    async edit(callback: (builder: any) => void, options: any = {}) {
      const before = this.document.text;
      const operations: Array<{ range: Range; value: string }> = [];
      const builder = {
        replace: (range: Range, value: string) =>
          operations.push({ range, value }),
        insert: (_position: Position, value: string) => {
          operations.push({
            range: new Range(0, 0, 0, 0),
            value,
          });
        },
        delete: () => undefined,
      };
      callback(builder);
      let text = this.document.text;
      for (const operation of operations) {
        const start = this.document.offsetAt(operation.range.start);
        const end = this.document.offsetAt(operation.range.end);
        text = text.slice(0, start) + operation.value + text.slice(end);
      }
      this.document.text = text;
      this.edits.push({ options, before, after: text });
      state.editOrder.push(this.document.filePath);
      return true;
    }
    setDecorations(type: any, ranges: any[]) {
      this.decorations.set(type, ranges);
    }
    revealRange() {}
  }

  const state = {
    editors: [] as FakeEditor[],
    documents: [] as FakeDocument[],
    diagnostics: new Map<string, any[]>(),
    decorationTypes: [] as Array<{ dispose: () => void }>,
    editOrder: [] as string[],
    showCalls: 0,
  };

  const ensureDocument = (filePath: string, text?: string): FakeDocument => {
    let document = state.documents.find((d) => d.filePath === filePath);
    if (!document) {
      document = new FakeDocument(
        filePath,
        text ?? fs.readFileSync(filePath, "utf8"),
      );
      state.documents.push(document);
    }
    return document;
  };

  const vscode = {
    Position,
    Range,
    Selection,
    Uri: {
      file: (filePath: string) => ({
        fsPath: filePath,
        path: filePath,
        scheme: "file",
        toString: () => `file://${filePath}`,
      }),
    },
    DiagnosticSeverity: { Error: 0, Warning: 1, Information: 2, Hint: 3 },
    DecorationRangeBehavior: { OpenOpen: 0, ClosedClosed: 1 },
    OverviewRulerLane: { Left: 1, Center: 2, Right: 4, Full: 7 },
    window: {
      get visibleTextEditors() {
        return state.editors;
      },
      activeTextEditor: undefined as FakeEditor | undefined,
      createTextEditorDecorationType: (options: any) => {
        const type = { options, dispose: () => undefined };
        state.decorationTypes.push(type);
        return type;
      },
      showTextDocument: async (document: FakeDocument) => {
        state.showCalls += 1;
        let editor = state.editors.find(
          (candidate) => candidate.document.uri.fsPath === document.uri.fsPath,
        );
        if (!editor) {
          editor = new FakeEditor(document);
          state.editors.push(editor);
        }
        return editor;
      },
    },
    workspace: {
      get textDocuments() {
        return state.documents;
      },
      openTextDocument: async (uri: { fsPath: string }) =>
        ensureDocument(uri.fsPath),
    },
    languages: {
      getDiagnostics: (uri: { fsPath: string }) =>
        state.diagnostics.get(uri.fsPath) ?? [],
    },
  };

  return {
    state,
    vscode,
    ensureDocument,
    openEditor(filePath: string, text?: string) {
      const document = ensureDocument(filePath, text);
      const editor = new FakeEditor(document);
      state.editors.push(editor);
      return { editor, document };
    },
    reset() {
      state.editors = [];
      state.documents = [];
      state.diagnostics.clear();
      state.decorationTypes = [];
      state.editOrder = [];
      state.showCalls = 0;
    },
    Position,
    Range,
    FakeDocument,
  };
});

vi.mock("vscode", () => mock.vscode);

import {
  changedLineIndexes,
  computeMinimalChange,
  LiveEditController,
} from "./LiveEditController";
import type { AgentEvent } from "core/protocol/agentEvents";

let workspaceRoot: string;
let controller: LiveEditController | undefined;
let notices: string[];

function makeController(
  overrides: Partial<ConstructorParameters<typeof LiveEditController>[0]> = {},
) {
  notices = [];
  controller = new LiveEditController({
    sessionId: "session-1",
    workspaceRoot,
    emitNotice: (message) => notices.push(message),
    minIntervalMs: 0,
    lingerMs: 0,
    diagnosticDelayMs: 0,
    ...overrides,
  });
  return controller;
}

function file(name: string, content: string): string {
  const full = path.join(workspaceRoot, name);
  fs.mkdirSync(path.dirname(full), { recursive: true });
  fs.writeFileSync(full, content, "utf8");
  return full;
}

function event(type: AgentEvent["type"], extra: Record<string, unknown>) {
  return {
    type,
    sessionId: "session-1",
    turnId: "turn-1",
    seq: 1,
    timestamp: Date.now(),
    ...extra,
  } as AgentEvent;
}

function delta(
  toolCallId: string,
  toolName: string,
  argumentsStr: string,
  fragment = "",
) {
  return { toolCallId, toolName, argumentsStr, fragment };
}

async function settle(): Promise<void> {
  await new Promise((resolve) => setTimeout(resolve, 10));
}

beforeEach(() => {
  workspaceRoot = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-live-edit-"));
  mock.reset();
});

afterEach(() => {
  controller?.dispose();
  controller = undefined;
  fs.rmSync(workspaceRoot, { recursive: true, force: true });
});

describe("partialArguments", () => {
  it("decodes an incomplete string field and finishes it later", () => {
    const partial = readJsonStringField(
      '{"filepath":"a.ts","content":"hel',
      "content",
    );
    expect(partial?.value).toBe("hel");
    expect(partial?.complete).toBe(false);
    expect(partial?.started).toBe(true);

    const complete = readJsonStringField(
      '{"filepath":"a.ts","content":"hello\\nworld"}',
      "content",
    );
    expect(complete?.value).toBe("hello\nworld");
    expect(complete?.complete).toBe(true);
  });

  it("splits a multi-edit array as it streams", () => {
    const raw =
      '{"file_path":"a.ts","edits":[{"old_string":"one","new_string":"uno"},{"old_string":"two","new_string":"do';
    const edits = parsePartialMultiEdits(raw);
    expect(edits).toHaveLength(2);
    expect(edits[0].oldString?.value).toBe("one");
    expect(edits[0].newString?.value).toBe("uno");
    expect(edits[1].newString?.value).toBe("do");
    expect(edits[1].newString?.complete).toBe(false);
  });

  it("parses add and update sections from a partial patch", () => {
    const files = parsePartialApplyPatch(
      "*** Begin Patch\n*** Add File: new.ts\n+const a = 1;\n+const b",
    );
    expect(files).toHaveLength(1);
    expect(files[0].kind).toBe("add");
    expect(files[0].added).toEqual(["const a = 1;", "const b"]);

    const update = parsePartialApplyPatch(
      "*** Begin Patch\n*** Update File: a.ts\n@@\n-old\n+new\n",
    );
    expect(update[0].hunks[0].remove).toEqual(["old"]);
    expect(update[0].hunks[0].add).toEqual(["new"]);
  });

  it("returns progressive targets for Write and Edit", () => {
    const write = extractToolTargets(
      "Write",
      '{"filepath":"a.ts","content":"const x = 1;',
    );
    expect(write[0].content("old")).toBe("const x = 1;");

    const edit = extractToolTargets(
      "Edit",
      '{"file_path":"a.ts","old_string":"old","new_string":"ne',
    );
    expect(edit[0].content("const old = 1;")).toBe("const ne = 1;");

    const notStarted = extractToolTargets(
      "Edit",
      '{"file_path":"a.ts","old_string":"old","new_str',
    );
    expect(notStarted).toHaveLength(0);
  });
});

describe("minimal edits", () => {
  it("computes the changed span only", () => {
    expect(computeMinimalChange("abcdef", "abXYef")).toEqual({
      start: 2,
      end: 4,
      insert: "XY",
    });
    expect(computeMinimalChange("same", "same")).toBeUndefined();
  });

  it("maps changed lines in the new text", () => {
    expect(changedLineIndexes("a\nb\nc\n", "a\nB\nc\n")).toEqual([1]);
    expect(changedLineIndexes("a\n", "a\nb\n")).toEqual([1]);
  });
});

describe("LiveEditController", () => {
  it("streams Write content into the editor in one undo group", async () => {
    const target = file("sample.ts", "const a = 1;\n");
    const { editor } = mock.openEditor(target, "const a = 1;\n");
    const live = makeController();

    live.onToolCallDelta(
      delta(
        "call-1",
        "Write",
        '{"filepath":"sample.ts","content":"const a = 1;\nconst b',
      ),
    );
    live.onToolCallDelta(
      delta(
        "call-1",
        "Write",
        '{"filepath":"sample.ts","content":"const a = 1;\nconst b = 2;\n"}',
      ),
    );
    await live.flushNow();

    expect(editor.document.getText()).toBe("const a = 1;\nconst b = 2;\n");
    expect(editor.edits).toHaveLength(1);
    expect(editor.edits[0].options).toEqual({
      undoStopBefore: true,
      undoStopAfter: false,
    });

    live.onToolCallDelta(
      delta(
        "call-1",
        "Write",
        '{"filepath":"sample.ts","content":"const a = 1;\nconst b = 2;\nconst c = 3;\n"}',
      ),
    );
    await live.flushNow();

    expect(editor.edits).toHaveLength(2);
    expect(editor.edits[1].options).toEqual({
      undoStopBefore: false,
      undoStopAfter: false,
    });
    expect(editor.edits[0].options.undoStopBefore).toBe(true);
    expect(editor.document.getText()).toContain("const c = 3;");
  });

  it("highlights changed lines in yellow and clears them after the stream", async () => {
    const target = file("sample.ts", "line1\nline2\n");
    const { editor } = mock.openEditor(target, "line1\nline2\n");
    const live = makeController({ lingerMs: 5 });

    live.onToolCallDelta(
      delta(
        "call-1",
        "Write",
        '{"filepath":"sample.ts","content":"line1\nline2 changed\nline3\n"}',
      ),
    );
    await live.flushNow();

    const [changedType, activeType] = mock.state.decorationTypes;
    const changedRanges = editor.decorations.get(changedType) ?? [];
    const activeRanges = editor.decorations.get(activeType) ?? [];
    expect(changedRanges.length).toBeGreaterThan(0);
    expect(changedRanges.some((range: any) => range.start.line === 1)).toBe(
      true,
    );
    expect(activeRanges[0]?.start.line).toBe(2);

    fs.writeFileSync(target, "line1\nline2 changed\nline3\n", "utf8");
    await live.finishTool("call-1", "done");
    await settle();

    expect(editor.decorations.get(changedType)).toEqual([]);
    expect(editor.decorations.get(activeType)).toEqual([]);
  });

  it("reverts speculative text when a tool is denied", async () => {
    const target = file("sample.ts", "original\n");
    const { editor } = mock.openEditor(target, "original\n");
    const live = makeController();

    live.onToolCallDelta(
      delta(
        "call-1",
        "Write",
        '{"filepath":"sample.ts","content":"speculative\n"}',
      ),
    );
    await live.flushNow();
    expect(editor.document.getText()).toBe("speculative\n");

    live.onEngineEvent(
      event("permission.requested", {
        requestId: "req-1",
        toolCallId: "call-1",
        toolName: "Write",
        toolArgs: {},
      }),
    );
    live.onEngineEvent(
      event("permission.resolved", {
        requestId: "req-1",
        approved: false,
      }),
    );
    await live.flushNow();

    expect(editor.document.getText()).toBe("original\n");
    const [changedType] = mock.state.decorationTypes;
    expect(editor.decorations.get(changedType)).toEqual([]);
  });

  it("streams an Edit replacement progressively", async () => {
    const target = file("sample.ts", "const a = 1;\nconst b = 2;\n");
    const { editor } = mock.openEditor(target, "const a = 1;\nconst b = 2;\n");
    const live = makeController();

    live.onToolCallDelta(
      delta(
        "call-1",
        "Edit",
        '{"file_path":"sample.ts","old_string":"const b = 2;","new_string":"const b = 20',
      ),
    );
    await live.flushNow();
    expect(editor.document.getText()).toBe("const a = 1;\nconst b = 20\n");

    live.onToolCallDelta(
      delta(
        "call-1",
        "Edit",
        '{"file_path":"sample.ts","old_string":"const b = 2;","new_string":"const b = 20;"}',
      ),
    );
    await live.flushNow();
    expect(editor.document.getText()).toBe("const a = 1;\nconst b = 20;\n");
  });

  it("applies MultiEdit operations in order", async () => {
    const target = file("sample.ts", "one\ntwo\n");
    const { editor } = mock.openEditor(target, "one\ntwo\n");
    const live = makeController();

    live.onToolCallDelta(
      delta(
        "call-1",
        "MultiEdit",
        '{"file_path":"sample.ts","edits":[{"old_string":"one","new_string":"uno"},{"old_string":"two","new_string":"dos"}]}',
      ),
    );
    await live.flushNow();
    expect(editor.document.getText()).toBe("uno\ndos\n");
  });

  it("applies ApplyPatch files in patch order", async () => {
    const first = file("a.txt", "one\ntwo\n");
    const second = file("b.txt", "alpha\n");
    const firstOpen = mock.openEditor(first, "one\ntwo\n");
    const secondOpen = mock.openEditor(second, "alpha\n");
    const live = makeController();

    const patch = JSON.stringify({
      patch:
        "*** Begin Patch\n*** Update File: a.txt\n@@\n-two\n+deux\n*** Update File: b.txt\n@@\n-alpha\n+beta\n*** End Patch",
    });
    const split = patch.indexOf("Update File: b.txt");
    live.onToolCallDelta(delta("call-1", "ApplyPatch", patch.slice(0, split)));
    await live.flushNow();
    live.onToolCallDelta(delta("call-1", "ApplyPatch", patch));
    await live.flushNow();

    expect(firstOpen.editor.document.getText()).toBe("one\ndeux\n");
    expect(secondOpen.editor.document.getText()).toBe("beta\n");
    const edits = mock.state.editOrder.map((entry) => path.basename(entry));
    expect(edits.slice(-2)).toEqual(["a.txt", "b.txt"]);
  });

  it("batches rapid deltas instead of editing on every fragment", async () => {
    const target = file("sample.ts", "");
    const { editor } = mock.openEditor(target, "");
    const live = makeController({ minIntervalMs: 10_000 });

    for (let i = 1; i <= 20; i++) {
      live.onToolCallDelta(
        delta(
          "call-1",
          "Write",
          JSON.stringify({
            filepath: "sample.ts",
            content: "x".repeat(i),
          }),
        ),
      );
    }
    expect(editor.edits).toHaveLength(0);
    await live.flushNow();
    expect(editor.edits).toHaveLength(1);
    expect(editor.document.getText()).toBe("x".repeat(20));
  });

  it("reports editor errors to the chat and dedupes them", async () => {
    const target = file("sample.ts", "const a = 1;\n");
    mock.openEditor(target, "const a = 1;\n");
    mock.state.diagnostics.set(target, [
      {
        severity: mock.vscode.DiagnosticSeverity.Error,
        message: "Cannot find name 'a'.",
        range: new mock.Range(0, 6, 0, 7),
      },
    ]);
    const live = makeController({ diagnosticDelayMs: 0 });

    live.onToolCallDelta(
      delta(
        "call-1",
        "Write",
        '{"filepath":"sample.ts","content":"const a = 1;\n"}',
      ),
    );
    live.onToolCallDelta(
      delta(
        "call-1",
        "Write",
        '{"filepath":"sample.ts","content":"const a = 1;\n// next\n"}',
      ),
    );
    await live.flushNow();
    await settle();

    expect(notices).toHaveLength(1);
    expect(notices[0]).toContain("Diagnostics in sample.ts");
    expect(notices[0]).toContain("line 1, col 7: Cannot find name 'a'.");

    live.onToolCallDelta(
      delta(
        "call-1",
        "Write",
        '{"filepath":"sample.ts","content":"const a = 1;\n// next\n// more\n"}',
      ),
    );
    await live.flushNow();
    await settle();
    expect(notices).toHaveLength(1);

    mock.state.diagnostics.set(target, [
      {
        severity: mock.vscode.DiagnosticSeverity.Error,
        message: "Missing semicolon.",
        range: new mock.Range(1, 0, 1, 2),
      },
    ]);
    live.onToolCallDelta(
      delta(
        "call-1",
        "Write",
        '{"filepath":"sample.ts","content":"const a = 1;\n// next\n// more\n// end\n"}',
      ),
    );
    await live.flushNow();
    await settle();
    expect(notices).toHaveLength(2);
    expect(notices[1]).toContain("Missing semicolon.");
  });

  it("renders ACP edit segments and reconciles on end", async () => {
    const target = file("acp.ts", "const a = 1;\n");
    const { editor } = mock.openEditor(target, "const a = 1;\n");
    const live = makeController();

    live.onEditEvent({
      editId: "edit-1",
      path: target,
      phase: "begin",
      toolName: "Write",
    });
    live.onEditEvent({
      editId: "edit-1",
      path: target,
      phase: "segment",
      toolName: "Write",
      newText: "const a = 1;\nconst b",
    });
    await live.flushNow();
    expect(editor.document.getText()).toBe("const a = 1;\nconst b");

    live.onEditEvent({
      editId: "edit-1",
      path: target,
      phase: "segment",
      toolName: "Write",
      newText: "const a = 1;\nconst b = 2;\n",
    });
    await live.flushNow();
    expect(editor.document.getText()).toBe("const a = 1;\nconst b = 2;\n");

    fs.writeFileSync(target, "const a = 1;\nconst b = 2;\n", "utf8");
    live.onEditEvent({
      editId: "edit-1",
      path: target,
      phase: "end",
      toolName: "Write",
      newText: "const a = 1;\nconst b = 2;\n",
    });
    await settle();
    const [changedType] = mock.state.decorationTypes;
    expect(editor.decorations.get(changedType)).toEqual([]);
  });

  it("drops an ACP edit segment that arrives out of order", async () => {
    const target = file("ordered.ts", "base\n");
    const { editor } = mock.openEditor(target, "base\n");
    const live = makeController();

    live.onEditEvent({
      editId: "edit-ordered",
      path: target,
      phase: "segment",
      toolName: "Write",
      newText: "base\nsecond\n",
      seq: 2,
    });
    live.onEditEvent({
      editId: "edit-ordered",
      path: target,
      phase: "segment",
      toolName: "Write",
      newText: "base\n",
      seq: 1,
    });
    await live.flushNow();
    expect(editor.document.getText()).toBe("base\nsecond\n");
  });

  it("restores the buffer when an ACP edit ends without touching disk", async () => {
    const target = file("acp-fail.ts", "original\n");
    const { editor } = mock.openEditor(target, "original\n");
    const live = makeController();

    live.onEditEvent({
      editId: "edit-2",
      path: target,
      phase: "segment",
      toolName: "Write",
      newText: "speculative\n",
    });
    await live.flushNow();
    expect(editor.document.getText()).toBe("speculative\n");

    live.onEditEvent({
      editId: "edit-2",
      path: target,
      phase: "end",
      toolName: "Write",
      newText: "original\n",
    });
    await settle();
    expect(editor.document.getText()).toBe("original\n");
  });

  it("clears decorations on dispose", async () => {
    const target = file("sample.ts", "a\n");
    const { editor } = mock.openEditor(target, "a\n");
    const live = makeController();

    live.onToolCallDelta(
      delta("call-1", "Write", '{"filepath":"sample.ts","content":"b\n"}'),
    );
    await live.flushNow();
    const [changedType] = mock.state.decorationTypes;
    expect(editor.decorations.get(changedType)?.length).toBeGreaterThan(0);

    live.dispose();
    expect(editor.decorations.get(changedType)).toEqual([]);
    expect(
      mock.state.decorationTypes.every(
        (type) => typeof type.dispose === "function",
      ),
    ).toBe(true);
  });
});
