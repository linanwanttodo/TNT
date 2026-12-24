import * as vscode from "vscode";

import { getMetaKeyLabel } from "../util/util";
import {
  buildSelectionHintParts,
  isSelectionHintVisible,
} from "./selectionHintActions";

function actionPart(value: string, command: string): vscode.InlayHintLabelPart {
  const part = new vscode.InlayHintLabelPart(value);
  (part as any).command = {
    title: value,
    command,
  };
  return part;
}

/**
 * Clickable "Add to Chat" / "Edit" actions shown next to a non-empty editor
 * selection. Native inlay hints give us click targets, unlike a decoration.
 */
export function setupSelectionHints(context: vscode.ExtensionContext) {
  const emitter = new vscode.EventEmitter<void>();

  const provider: vscode.InlayHintsProvider = {
    onDidChangeInlayHints: emitter.event,
    provideInlayHints(document, range) {
      const editor = vscode.window.activeTextEditor;
      if (!editor || editor.document !== document) {
        return [];
      }

      const selection = editor.selection;
      if (
        selection.isEmpty ||
        !isSelectionHintVisible(
          selection.start.line * 100000 + selection.start.character,
          selection.end.line * 100000 + selection.end.character,
          range.start.line * 100000 + range.start.character,
          range.end.line * 100000 + range.end.character,
        )
      ) {
        return [];
      }

      const parts = buildSelectionHintParts(getMetaKeyLabel()).map((part) =>
        part.command
          ? actionPart(part.value, part.command)
          : new vscode.InlayHintLabelPart(part.value),
      );
      const hint = new vscode.InlayHint(
        selection.end,
        parts,
        vscode.InlayHintKind.Parameter,
      );
      hint.paddingLeft = true;
      hint.tooltip = "TNT selection actions";
      return [hint];
    },
  };

  const registration = (
    vscode.languages as unknown as {
      registerInlayHintsProvider?: (
        selector: vscode.DocumentSelector,
        provider: vscode.InlayHintsProvider,
      ) => vscode.Disposable;
    }
  ).registerInlayHintsProvider?.({ scheme: "*" }, provider);

  if (registration) {
    context.subscriptions.push(registration);
  }

  context.subscriptions.push(
    emitter,
    vscode.window.onDidChangeTextEditorSelection(() => emitter.fire()),
    vscode.window.onDidChangeActiveTextEditor(() => emitter.fire()),
  );
}
