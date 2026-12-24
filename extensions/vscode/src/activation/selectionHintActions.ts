export interface SelectionHintPart {
  value: string;
  command?: string;
}

/**
 * Actions shown in the editor next to a non-empty selection. Kept as plain
 * data so the command order and shortcuts are unit tested without vscode.
 */
export function buildSelectionHintParts(
  metaKeyLabel: string,
): SelectionHintPart[] {
  return [
    {
      value: "Add to Chat",
      command: "tnt.focusContinueInputWithoutClear",
    },
    { value: ` ${metaKeyLabel}+L   ` },
    {
      value: "Edit",
      command: "tnt.focusEdit",
    },
    { value: ` ${metaKeyLabel}+I` },
  ];
}

export function isSelectionHintVisible(
  selectionStart: number,
  selectionEnd: number,
  visibleStart: number,
  visibleEnd: number,
): boolean {
  if (selectionStart === selectionEnd) {
    return false;
  }
  return visibleStart <= selectionEnd && selectionStart <= visibleEnd;
}
