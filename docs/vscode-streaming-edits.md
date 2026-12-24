# Streaming edits in the VS Code editor

Agent edit tools (`Write`, `Edit`, `MultiEdit`, and `ApplyPatch`) now appear in
the editor while the model is still writing their arguments, instead of only
after the file is written on disk.

## What the user sees

- **Live content.** As the model streams a tool call's JSON arguments, the
  extension parses the growing `filepath`, `content`, `old_string`,
  `new_string`, `edits`, and patch fields and applies the resulting text to
  the open editor. The editor shows the change being typed in.
- **Yellow line highlights.** Changed lines get a yellow whole-line decoration;
  the most recently changed line gets a stronger accent. Unchanged lines keep
  their normal appearance. Highlights stay for a short linger after the tool
  finishes and are cleared when they fade or when the turn ends.
- **Multi-file order.** `ApplyPatch` targets are applied in patch order. Files
  are opened as preview tabs without stealing focus.
- **Live diagnostics.** After each applied batch (debounced) and when the tool
  finishes, the extension reads `vscode.languages.getDiagnostics` for the edited
  file. New or changed error diagnostics are posted to the chat as an engine
  notice; the same diagnostic set is never reported twice in a row.
- **Undo and cursor.** Every batch applies only the smallest changed text span,
  so the cursor and selection stay where they were. The first edit opens one
  undo group (`undoStopBefore: true`) and every later batch joins it
  (`undoStopBefore: false`, `undoStopAfter: false`), so a single Undo returns
  the file to its pre-edit text.
- **Rollback.** If the user denies the permission prompt, the turn is
  interrupted, or the tool errors, the speculative editor text is restored to
  its original content and the decorations are cleared. If the tool succeeds,
  the buffer is reconciled with the disk content and saved.

## How it is wired

1. `core/stream/chunkProcessing.ts` emits `onToolCallDelta` for every streamed
   argument fragment, carrying the tool call id, tool name, and accumulated
   JSON text. Callbacks keep the existing event contract unchanged.
2. `extensions/vscode/src/engine/VsCodeEngineHost.ts` forwards optional
   `callbacks` to the shared engine turn.
3. `extensions/vscode/src/extension/VsCodeMessenger.ts` creates one
   `LiveEditController` per turn, feeds it `onToolCallDelta` and engine events,
   and turns its diagnostic notices into `agent/event` notice events.
4. `extensions/vscode/src/liveEdit/partialArguments.ts` extracts edit targets
   from incomplete JSON: unfinished string fields are decoded up to the cut,
   multi-edit arrays are split as objects close, and partial patches are
   applied hunk by hunk with the same matching rules as `ApplyPatch`.
5. `extensions/vscode/src/liveEdit/LiveEditController.ts` throttles deltas
   (default 40 ms), applies minimal text changes through `TextEditorEdit`,
   manages decorations, diagnostics, rollback, and the undo group.
6. The webview projects `notice` events into the chat as host messages
   (`sessionSlice.ts`), so diagnostics are visible without entering session
   history or model context.

## Limits

- New files that do not exist on disk yet are not streamed into a VS Code
  document, because VS Code cannot bind an editor to an absent path; the normal
  tool execution creates them and the result is shown when the file opens.
- `Delete` patch sections are not previewed; the tool deletes them normally.
- Very large files stay responsive through the 40 ms throttle, batching rapid
  fragments into a single `TextEditorEdit` call per interval.

## Tests

- `core/stream/toolCallDelta.vitest.ts` covers the argument delta callback.
- `extensions/vscode/src/liveEdit/LiveEditController.test.ts` mocks the VS Code
  editor API and covers progressive streaming, undo options, cursor-safe
  minimal diffs, yellow decorations and cleanup, permission-denied rollback,
  multi-file patch order, delta batching, and diagnostic notices with dedupe.
