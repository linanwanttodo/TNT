import { useMemo } from "react";
import Shortcut from "../../../../components/gui/Shortcut";
import { translate, useTranslation } from "../../../../i18n";
import { isJetBrains } from "../../../../util";

interface KeyboardShortcutProps {
  shortcut: string;
  description: string;
  isEven: boolean;
}

function KeyboardShortcut(props: KeyboardShortcutProps) {
  return (
    <div
      className={`flex flex-col items-start p-2 sm:flex-row sm:items-center ${props.isEven ? "" : "bg-table-oddRow"}`}
    >
      <div className="w-full flex-grow pb-1 pr-4 sm:w-auto sm:pb-0">
        <span className="block break-words text-xs">{props.description}:</span>
      </div>
      <div className="flex-shrink-0 whitespace-nowrap">
        <Shortcut>{props.shortcut}</Shortcut>
      </div>
    </div>
  );
}

// Shortcut strings will be rendered correctly based on the platform by the Shortcut component
const vscodeShortcuts: { shortcut: string; descriptionKey: string }[] = [
  { shortcut: "cmd '", descriptionKey: "help.sc.toggleModel" },
  { shortcut: "cmd I", descriptionKey: "help.sc.editCode" },
  { shortcut: "cmd L", descriptionKey: "help.sc.newChat" },
  { shortcut: "cmd backspace", descriptionKey: "help.sc.cancel" },
  { shortcut: "cmd shift I", descriptionKey: "help.sc.toggleInlineEdit" },
  { shortcut: "cmd shift L", descriptionKey: "help.sc.focusChat" },
  { shortcut: "cmd shift R", descriptionKey: "help.sc.debugTerminal" },
  { shortcut: "cmd shift backspace", descriptionKey: "help.sc.rejectDiff" },
  { shortcut: "cmd shift enter", descriptionKey: "help.sc.acceptDiff" },
  { shortcut: "alt cmd N", descriptionKey: "help.sc.rejectTop" },
  { shortcut: "alt cmd Y", descriptionKey: "help.sc.acceptTop" },
  { shortcut: "cmd K cmd A", descriptionKey: "help.sc.toggleAutocomplete" },
  { shortcut: "cmd alt space", descriptionKey: "help.sc.forceAutocomplete" },
  { shortcut: "cmd K cmd M", descriptionKey: "help.sc.fullScreen" },
];

const jetbrainsShortcuts: { shortcut: string; descriptionKey: string }[] = [
  { shortcut: "cmd '", descriptionKey: "help.sc.toggleModel" },
  { shortcut: "cmd I", descriptionKey: "help.sc.editCode" },
  { shortcut: "cmd J", descriptionKey: "help.sc.newChat" },
  { shortcut: "cmd backspace", descriptionKey: "help.sc.cancel" },
  { shortcut: "cmd shift I", descriptionKey: "help.sc.toggleInlineEdit" },
  { shortcut: "cmd shift J", descriptionKey: "help.sc.focusChat" },
  { shortcut: "cmd shift backspace", descriptionKey: "help.sc.rejectDiff" },
  { shortcut: "cmd shift enter", descriptionKey: "help.sc.acceptDiff" },
  { shortcut: "alt shift J", descriptionKey: "help.sc.quickInput" },
  { shortcut: "alt cmd J", descriptionKey: "help.sc.toggleSidebar" },
];

function KeyboardShortcuts() {
  useTranslation();
  const shortcuts = useMemo(() => {
    return isJetBrains() ? jetbrainsShortcuts : vscodeShortcuts;
  }, []);

  return (
    <div className="h-full overflow-auto">
      <h3 className="mb-3 text-xl">{translate("keyboard.title")}</h3>
      <div>
        {shortcuts.map((shortcut, i) => {
          return (
            <KeyboardShortcut
              key={i}
              shortcut={shortcut.shortcut}
              description={translate(shortcut.descriptionKey)}
              isEven={i % 2 === 0}
            />
          );
        })}
      </div>
    </div>
  );
}

export default KeyboardShortcuts;
