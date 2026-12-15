import * as vscode from "vscode";

import { getMetaKeyLabel } from "../util/util";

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
      if (selection.isEmpty || !range.contains(selection.end)) {
        return [];
      }

      const hint = new vscode.InlayHint(
        selection.end,
        [
          actionPart("Add to Chat", "tnt.focusContinueInputWithoutClear"),
          { value: ` ${getMetaKeyLabel()}+L   ` },
          actionPart("Edit", "tnt.addCurrentSelectionToEdit"),
          { value: ` ${getMetaKeyLabel()}+I` },
        ],
        vscode.InlayHintKind.Parameter,
      );
      hint.paddingLeft = true;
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
