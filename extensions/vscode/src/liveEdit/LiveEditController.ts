import * as fs from "fs";
import * as path from "path";

import { myersDiff } from "core/diff/myers";
import type { AgentEditEvent, AgentEvent } from "core/protocol/agentEvents";
import * as vscode from "vscode";

import {
  extractToolTargets,
  isLiveEditTool,
} from "core/edit/liveEdit/partialArguments.js";

export interface ToolCallDelta {
  toolCallId: string;
  toolName: string;
  argumentsStr: string;
  fragment: string;
}

export interface LiveEditControllerOptions {
  sessionId: string;
  workspaceRoot: string;
  /** Where live diagnostic summaries are sent; the host turns this into a notice. */
  emitNotice: (message: string) => void;
  /** How often buffered deltas may hit the editor. */
  minIntervalMs?: number;
  /** How long finished highlights stay visible before fading out. */
  lingerMs?: number;
  /** How long after the last applied change diagnostics are re-read. */
  diagnosticDelayMs?: number;
}

interface FileEditState {
  toolCallId: string;
  filePath: string;
  order: number;
  original: string;
  applied: string;
  desired: string;
  finished: boolean;
  reverted: boolean;
  undoStarted: boolean;
  editor?: vscode.TextEditor;
  decorationRanges: vscode.Range[];
  activeRange?: vscode.Range;
  diagnosticTimer?: ReturnType<typeof setTimeout>;
  highlightTimer?: ReturnType<typeof setTimeout>;
  lastDiagnosticSignature: string;
}

interface ToolEditState {
  toolCallId: string;
  toolName: string;
  status: "streaming" | "done" | "reverted";
  files: FileEditState[];
}

export interface MinimalChange {
  start: number;
  end: number;
  insert: string;
}

/**
 * The smallest single replacement that turns `before` into `after`. Applying
 * only the changed span keeps the cursor and selection where the user left
 * them; replacing the whole document on every delta would move the cursor to
 * the end of the streamed edit each time.
 */
export function computeMinimalChange(
  before: string,
  after: string,
): MinimalChange | undefined {
  if (before === after) {
    return undefined;
  }
  let start = 0;
  while (
    start < before.length &&
    start < after.length &&
    before[start] === after[start]
  ) {
    start += 1;
  }
  let beforeEnd = before.length;
  let afterEnd = after.length;
  while (
    beforeEnd > start &&
    afterEnd > start &&
    before[beforeEnd - 1] === after[afterEnd - 1]
  ) {
    beforeEnd -= 1;
    afterEnd -= 1;
  }
  return {
    start,
    end: beforeEnd,
    insert: after.slice(start, afterEnd),
  };
}

/** Lines in the new text that differ from the original, as merged ranges. */
export function changedLineIndexes(
  original: string,
  current: string,
): number[] {
  const lines = current.split("\n");
  const changed = new Set<number>();
  let newLine = 0;
  for (const entry of myersDiff(original, current)) {
    if (entry.type === "same") {
      newLine += 1;
    } else if (entry.type === "new") {
      changed.add(newLine);
      newLine += 1;
    } else {
      changed.add(
        Math.min(Math.max(newLine, 0), Math.max(lines.length - 1, 0)),
      );
    }
  }
  return [...changed]
    .filter((line) => line < lines.length)
    .sort((a, b) => a - b);
}

function lineRanges(lineNumbers: number[], lineCount: number): vscode.Range[] {
  const ranges: vscode.Range[] = [];
  let start: number | undefined;
  let previous: number | undefined;
  const flush = () => {
    if (start === undefined || previous === undefined) return;
    const startLine = Math.min(start, Math.max(lineCount - 1, 0));
    const endLine = Math.min(previous, Math.max(lineCount - 1, 0));
    ranges.push(
      new vscode.Range(startLine, 0, endLine, Number.MAX_SAFE_INTEGER),
    );
    start = undefined;
    previous = undefined;
  };
  for (const line of lineNumbers) {
    if (
      start !== undefined &&
      previous !== undefined &&
      line === previous + 1
    ) {
      previous = line;
      continue;
    }
    flush();
    start = line;
    previous = line;
  }
  flush();
  return ranges;
}

/**
 * Applies edit-tool arguments to open editors while the model is still
 * streaming them, highlights the changed lines in yellow, and reports editor
 * diagnostics back to the chat. One controller serves one turn; every apply
 * joins a single undo group so one Undo returns the file to its pre-edit text.
 */
export class LiveEditController {
  private readonly tools = new Map<string, ToolEditState>();
  private readonly editSequences = new Map<string, number>();
  private readonly permissionToolIds = new Map<string, string>();
  private readonly changedDecoration: vscode.TextEditorDecorationType;
  private readonly activeDecoration: vscode.TextEditorDecorationType;
  private readonly minIntervalMs: number;
  private readonly lingerMs: number;
  private readonly diagnosticDelayMs: number;
  private flushTimer: ReturnType<typeof setTimeout> | undefined;
  private flushChain: Promise<void> = Promise.resolve();
  private orderCounter = 0;
  private disposed = false;

  constructor(private readonly options: LiveEditControllerOptions) {
    this.minIntervalMs = options.minIntervalMs ?? 40;
    this.lingerMs = options.lingerMs ?? 1500;
    this.diagnosticDelayMs = options.diagnosticDelayMs ?? 350;
    const decorationType =
      vscode.window.createTextEditorDecorationType ??
      (() => ({ dispose: () => undefined }) as never);
    this.changedDecoration = decorationType({
      isWholeLine: true,
      backgroundColor: "rgba(255, 224, 51, 0.18)",
      overviewRulerColor: "rgba(255, 224, 51, 0.7)",
    });
    this.activeDecoration = decorationType({
      isWholeLine: true,
      backgroundColor: "rgba(255, 224, 51, 0.38)",
      border: "1px solid rgba(255, 224, 51, 0.6)",
      overviewRulerColor: "rgba(255, 224, 51, 0.9)",
    });
  }

  /** Feed one streamed argument fragment from the engine. */
  onToolCallDelta(delta: ToolCallDelta): void {
    if (this.disposed || !isLiveEditTool(delta.toolName)) {
      return;
    }
    let tool = this.tools.get(delta.toolCallId);
    if (!tool) {
      tool = {
        toolCallId: delta.toolCallId,
        toolName: delta.toolName,
        status: "streaming",
        files: [],
      };
      this.tools.set(delta.toolCallId, tool);
    }
    if (tool.status !== "streaming") {
      return;
    }

    const targets = extractToolTargets(delta.toolName, delta.argumentsStr);
    if (targets.length === 0) {
      return;
    }

    let changed = false;
    for (const target of targets) {
      if (this.applyDesiredPath(tool, target.path, target.content)) {
        changed = true;
      }
    }

    if (changed) {
      this.scheduleFlush();
    }
  }

  /**
   * Edit lifecycle coming through the ACP host. Segments carry the whole
   * desired file text the agent built so far, so the ACP path streams without
   * re-parsing tool arguments on this side.
   */
  onEditEvent(edit: AgentEditEvent): void {
    if (this.disposed) return;
    // Segments can arrive out of order when notifications and responses
    // interleave; a stale one would roll the editor back to shorter text.
    if (edit.seq !== undefined) {
      const last = this.editSequences.get(edit.editId);
      if (last !== undefined && edit.seq <= last) {
        return;
      }
      this.editSequences.set(edit.editId, edit.seq);
    }
    if (edit.phase === "begin") {
      if (!this.tools.has(edit.editId)) {
        this.tools.set(edit.editId, {
          toolCallId: edit.editId,
          toolName: edit.toolName ?? "Edit",
          status: "streaming",
          files: [],
        });
      }
      return;
    }
    if (edit.phase === "segment") {
      if (edit.newText === undefined) return;
      this.streamDesiredText(
        edit.editId,
        edit.toolName ?? "Edit",
        edit.path,
        edit.newText,
      );
      return;
    }
    if (edit.phase === "end") {
      void this.finishTool(edit.editId, "done");
    }
  }

  /** Apply one desired file text under an existing or new tool stream. */
  streamDesiredText(
    toolCallId: string,
    toolName: string,
    targetPath: string,
    desiredText: string,
  ): void {
    let tool = this.tools.get(toolCallId);
    if (!tool) {
      tool = {
        toolCallId,
        toolName,
        status: "streaming",
        files: [],
      };
      this.tools.set(toolCallId, tool);
    }
    if (tool.status !== "streaming") {
      return;
    }
    if (this.applyDesiredPath(tool, targetPath, () => desiredText)) {
      this.scheduleFlush();
    }
  }

  private applyDesiredPath(
    tool: ToolEditState,
    targetPath: string,
    content: (original: string) => string | undefined,
  ): boolean {
    const filePath = this.resolvePath(targetPath);
    if (!filePath) return false;
    let file = tool.files.find((candidate) => candidate.filePath === filePath);
    if (!file) {
      const original = this.readBaseline(filePath);
      const desired = content(original);
      if (desired === undefined) return false;
      file = {
        toolCallId: tool.toolCallId,
        filePath,
        order: this.orderCounter++,
        original,
        applied: original,
        desired,
        finished: false,
        reverted: false,
        undoStarted: false,
        decorationRanges: [],
        lastDiagnosticSignature: "",
      };
      tool.files.push(file);
      return true;
    }
    const desired = content(file.original);
    if (desired === undefined) return false;
    file.desired = desired;
    return true;
  }

  /** Engine events tell us when a speculative edit succeeded or must revert. */
  onEngineEvent(event: AgentEvent): void {
    if (this.disposed) return;
    if (event.type === "permission.requested") {
      if (event.toolCallId) {
        this.permissionToolIds.set(event.requestId, event.toolCallId);
      }
      return;
    }
    if (event.type === "permission.resolved") {
      const toolCallId = this.permissionToolIds.get(event.requestId);
      this.permissionToolIds.delete(event.requestId);
      if (!event.approved && toolCallId) {
        const tool = this.tools.get(toolCallId);
        if (tool) void this.enqueue(() => this.revertTool(tool));
      }
      return;
    }
    if (event.type === "tool.finished") {
      if (event.toolCallId) {
        void this.finishTool(event.toolCallId, event.status);
      }
      return;
    }
    if (
      event.type === "turn.completed" ||
      event.type === "turn.interrupted" ||
      event.type === "turn.failed"
    ) {
      void this.end();
    }
  }

  /** Wait for all pending deltas to reach the editor. */
  async flushNow(): Promise<void> {
    if (this.flushTimer) {
      clearTimeout(this.flushTimer);
      this.flushTimer = undefined;
    }
    await this.enqueue(() => this.flushPending());
  }

  /** Called when the tool has run; seals its highlight or reverts on failure. */
  async finishTool(toolCallId: string, status: string): Promise<void> {
    const tool = this.tools.get(toolCallId);
    if (!tool || tool.status !== "streaming") {
      return;
    }
    await this.flushNow();
    if (status !== "done") {
      await this.enqueue(() => this.revertTool(tool));
      return;
    }
    tool.status = "done";
    for (const file of tool.files) {
      if (file.reverted) continue;
      await this.enqueue(() => this.reconcileWithDisk(file));
      this.reportDiagnostics(file);
      file.finished = true;
      this.scheduleHighlightClear(file);
    }
  }

  /**
   * Turn finalization: anything that never ran successfully is rolled back so
   * no speculative text is left behind; finished highlights fade out shortly.
   */
  async end(): Promise<void> {
    if (this.disposed) return;
    if (this.flushTimer) {
      clearTimeout(this.flushTimer);
      this.flushTimer = undefined;
    }
    const pending = [...this.tools.values()];
    await this.flushNow();
    for (const tool of pending) {
      if (tool.status === "streaming") {
        await this.enqueue(() => this.revertTool(tool));
      } else if (tool.status === "done") {
        for (const file of tool.files) {
          this.scheduleHighlightClear(file);
        }
      }
    }
    this.permissionToolIds.clear();
  }

  dispose(): void {
    if (this.disposed) return;
    this.disposed = true;
    if (this.flushTimer) {
      clearTimeout(this.flushTimer);
      this.flushTimer = undefined;
    }
    for (const tool of this.tools.values()) {
      for (const file of tool.files) {
        if (file.diagnosticTimer) clearTimeout(file.diagnosticTimer);
        if (file.highlightTimer) clearTimeout(file.highlightTimer);
        this.clearDecorations(file);
      }
    }
    this.changedDecoration.dispose();
    this.activeDecoration.dispose();
  }

  private resolvePath(targetPath: string): string | undefined {
    const trimmed = targetPath.trim();
    if (!trimmed) return undefined;
    return path.isAbsolute(trimmed)
      ? trimmed
      : path.resolve(this.options.workspaceRoot, trimmed);
  }

  private readBaseline(filePath: string): string {
    const open = vscode.workspace.textDocuments?.find((document) =>
      this.samePath(document.uri, filePath),
    );
    if (open) {
      return open.getText();
    }
    try {
      return fs.readFileSync(filePath, "utf8");
    } catch {
      return "";
    }
  }

  private samePath(uri: vscode.Uri | undefined, filePath: string): boolean {
    if (!uri) return false;
    if (uri.fsPath === filePath) return true;
    try {
      return path.resolve(uri.fsPath ?? uri.path) === path.resolve(filePath);
    } catch {
      return false;
    }
  }

  private async ensureEditor(
    file: FileEditState,
  ): Promise<vscode.TextEditor | undefined> {
    const visible = vscode.window.visibleTextEditors?.find((editor) =>
      this.samePath(editor.document.uri, file.filePath),
    );
    if (visible) return visible;
    let document = vscode.workspace.textDocuments?.find((candidate) =>
      this.samePath(candidate.uri, file.filePath),
    );
    if (!document) {
      if (!fs.existsSync(file.filePath)) {
        return undefined;
      }
      try {
        document = await vscode.workspace.openTextDocument(
          vscode.Uri.file(file.filePath),
        );
      } catch {
        return undefined;
      }
    }
    try {
      return await vscode.window.showTextDocument(document, {
        preview: true,
        preserveFocus: true,
      });
    } catch {
      return undefined;
    }
  }

  private scheduleFlush(): void {
    if (this.flushTimer || this.disposed) return;
    this.flushTimer = setTimeout(() => {
      this.flushTimer = undefined;
      void this.enqueue(() => this.flushPending());
    }, this.minIntervalMs);
  }

  private enqueue(work: () => Promise<void>): Promise<void> {
    this.flushChain = this.flushChain.then(work).catch(() => undefined);
    return this.flushChain;
  }

  private async flushPending(): Promise<void> {
    if (this.disposed) return;
    for (const tool of this.tools.values()) {
      if (tool.status === "reverted") continue;
      for (const file of tool.files) {
        if (file.reverted || file.finished) continue;
        if (file.desired === file.applied) continue;
        await this.applyFile(file);
      }
    }
  }

  private async applyFile(file: FileEditState): Promise<void> {
    const editor = await this.ensureEditor(file);
    if (!editor) return;
    const change = computeMinimalChange(file.applied, file.desired);
    if (!change) {
      file.applied = file.desired;
      return;
    }
    const document = editor.document;
    // Offsets are computed against the snapshot we last wrote. If the buffer
    // no longer holds it - the user typed, undo ran, or a formatter touched
    // the file - applying this delta would rewrite an unrelated span. The
    // buffer wins: stop live editing this file instead of corrupting it.
    if (typeof document.getText === "function") {
      const current = document.getText();
      if (current !== file.applied) {
        file.reverted = true;
        this.options.emitNotice(
          `Live edit paused for ${file.filePath}: the document changed while the edit was streaming. Save or discard your change, then let the write finish.`,
        );
        return;
      }
    }
    const range = new vscode.Range(
      document.positionAt(change.start),
      document.positionAt(change.end),
    );
    file.editor = editor;
    const applied = await editor.edit(
      (builder) => builder.replace(range, change.insert),
      {
        undoStopBefore: !file.undoStarted,
        undoStopAfter: false,
      },
    );
    if (!applied) return;
    file.undoStarted = true;
    file.applied = file.desired;
    this.updateDecorations(editor, file);
    this.scheduleDiagnostics(file);
  }

  private updateDecorations(
    editor: vscode.TextEditor,
    file: FileEditState,
  ): void {
    const lineCount =
      editor.document.lineCount ?? file.applied.split("\n").length;
    const indexes = changedLineIndexes(file.original, file.applied);
    const ranges = lineRanges(indexes, lineCount);
    const activeLine = indexes[indexes.length - 1];
    const activeRange =
      activeLine === undefined
        ? undefined
        : new vscode.Range(
            Math.min(activeLine, Math.max(lineCount - 1, 0)),
            0,
            Math.min(activeLine, Math.max(lineCount - 1, 0)),
            Number.MAX_SAFE_INTEGER,
          );
    file.decorationRanges = ranges;
    file.activeRange = activeRange;
    editor.setDecorations(this.changedDecoration, ranges);
    editor.setDecorations(
      this.activeDecoration,
      activeRange ? [activeRange] : [],
    );
  }

  private clearDecorations(file: FileEditState): void {
    const editor =
      file.editor ??
      vscode.window.visibleTextEditors?.find((candidate) =>
        this.samePath(candidate.document.uri, file.filePath),
      );
    if (editor) {
      editor.setDecorations(this.changedDecoration, []);
      editor.setDecorations(this.activeDecoration, []);
    }
    file.decorationRanges = [];
    file.activeRange = undefined;
  }

  private scheduleHighlightClear(file: FileEditState): void {
    if (file.highlightTimer) clearTimeout(file.highlightTimer);
    file.highlightTimer = setTimeout(() => {
      file.highlightTimer = undefined;
      this.clearDecorations(file);
    }, this.lingerMs);
  }

  private scheduleDiagnostics(file: FileEditState): void {
    if (file.diagnosticTimer) clearTimeout(file.diagnosticTimer);
    file.diagnosticTimer = setTimeout(() => {
      file.diagnosticTimer = undefined;
      this.reportDiagnostics(file);
    }, this.diagnosticDelayMs);
  }

  private reportDiagnostics(file: FileEditState): void {
    if (this.disposed) return;
    const getDiagnostics = vscode.languages?.getDiagnostics;
    if (typeof getDiagnostics !== "function") return;
    let diagnostics: vscode.Diagnostic[] = [];
    try {
      if (typeof vscode.Uri?.file !== "function") return;
      const uri = vscode.Uri.file(file.filePath);
      diagnostics = (getDiagnostics(uri) ?? []).filter(
        (diagnostic) => diagnostic.severity === 0,
      );
    } catch {
      return;
    }
    const signature = diagnostics
      .map(
        (diagnostic) =>
          `${diagnostic.range.start.line}:${diagnostic.range.start.character}:${diagnostic.message}`,
      )
      .join("|");
    if (signature === file.lastDiagnosticSignature) return;
    file.lastDiagnosticSignature = signature;
    if (diagnostics.length === 0) return;
    const displayPath =
      path.relative(this.options.workspaceRoot, file.filePath) || file.filePath;
    const lines = diagnostics
      .slice(0, 8)
      .map(
        (diagnostic) =>
          `  line ${diagnostic.range.start.line + 1}, col ${
            diagnostic.range.start.character + 1
          }: ${diagnostic.message}`,
      );
    const suffix =
      diagnostics.length > lines.length
        ? `\n  ...and ${diagnostics.length - lines.length} more`
        : "";
    this.options.emitNotice(
      `Diagnostics in ${displayPath} after this edit (live):\n${lines.join(
        "\n",
      )}${suffix}`,
    );
  }

  private async reconcileWithDisk(file: FileEditState): Promise<void> {
    if (file.reverted) return;
    let diskContent: string | undefined;
    try {
      diskContent = fs.readFileSync(file.filePath, "utf8");
    } catch {
      diskContent = undefined;
    }
    if (diskContent !== undefined && diskContent !== file.applied) {
      const editor = await this.ensureEditor(file);
      if (
        editor &&
        typeof editor.document.getText === "function" &&
        editor.document.getText() !== file.applied
      ) {
        // Unsaved edits the model does not know about: reconciling would
        // overwrite them and the save below would put that on disk.
        this.options.emitNotice(
          `Live edit reconcile skipped for ${file.filePath}: the document has unsaved changes.`,
        );
        return;
      }
      if (editor) {
        const change = computeMinimalChange(file.applied, diskContent);
        if (change) {
          const document = editor.document;
          const range = new vscode.Range(
            document.positionAt(change.start),
            document.positionAt(change.end),
          );
          await editor.edit(
            (builder) => builder.replace(range, change.insert),
            { undoStopBefore: false, undoStopAfter: false },
          );
        }
        file.applied = diskContent;
        file.editor = editor;
        this.updateDecorations(editor, file);
      }
    }
    // Saving is only safe when the buffer still holds what this controller
    // wrote; otherwise it would commit the user's unsaved work as if it were
    // the model's output.
    const saveable =
      file.editor &&
      typeof file.editor.document.save === "function" &&
      (typeof file.editor.document.getText !== "function" ||
        file.editor.document.getText() === file.applied);
    if (saveable && file.editor) {
      try {
        await file.editor.document.save();
      } catch {
        // Saving only clears the dirty marker; a refusal leaves the buffer.
      }
    }
  }

  private async revertTool(tool: ToolEditState): Promise<void> {
    if (tool.status === "reverted") return;
    for (const file of tool.files) {
      if (file.reverted) continue;
      if (file.diagnosticTimer) {
        clearTimeout(file.diagnosticTimer);
        file.diagnosticTimer = undefined;
      }
      if (file.highlightTimer) {
        clearTimeout(file.highlightTimer);
        file.highlightTimer = undefined;
      }
      const editor =
        file.editor ??
        vscode.window.visibleTextEditors?.find((candidate) =>
          this.samePath(candidate.document.uri, file.filePath),
        );
      if (editor && file.applied !== file.original) {
        const change = computeMinimalChange(file.applied, file.original);
        if (change) {
          const document = editor.document;
          const range = new vscode.Range(
            document.positionAt(change.start),
            document.positionAt(change.end),
          );
          try {
            await editor.edit(
              (builder) => builder.replace(range, change.insert),
              { undoStopBefore: true, undoStopAfter: true },
            );
          } catch {
            // A closed editor cannot be reverted; the tool never wrote disk.
          }
        }
        file.applied = file.original;
      }
      this.clearDecorations(file);
      file.reverted = true;
    }
    tool.status = "reverted";
  }
}
