import {
  CheckIcon,
  ChevronDownIcon,
  ClipboardDocumentListIcon,
  HandRaisedIcon,
  PencilSquareIcon,
  QuestionMarkCircleIcon,
  ShieldExclamationIcon,
  SparklesIcon,
} from "@heroicons/react/24/outline";
import { useCallback, useContext, useEffect } from "react";
import { IdeMessengerContext } from "../../context/IdeMessenger";
import { useAppDispatch, useAppSelector } from "../../redux/hooks";
import {
  AgentPermissionMode,
  setPermissionMode,
} from "../../redux/slices/sessionSlice";
import { useMainEditor } from "../mainInput/TipTapEditor";
import { Listbox, ListboxButton, ListboxOption, ListboxOptions } from "../ui";

// Mode names stay in English in every locale: "Auto" is a mode name, not the
// word automatic, and translating them made two entries read as Manual.
// Icons mirror the visual language of the reference mode menu; the modes
// themselves are TNT's permission modes, unchanged.
const MODE_OPTIONS: {
  value: AgentPermissionMode;
  label: string;
  Icon: typeof SparklesIcon;
}[] = [
  { value: "auto", label: "Auto", Icon: SparklesIcon },
  { value: "default", label: "Manual", Icon: HandRaisedIcon },
  { value: "acceptEdits", label: "Accept edits", Icon: PencilSquareIcon },
  { value: "plan", label: "Plan", Icon: ClipboardDocumentListIcon },
  {
    value: "bypassPermissions",
    label: "Bypass permissions",
    Icon: ShieldExclamationIcon,
  },
  { value: "dontAsk", label: "Don't ask", Icon: QuestionMarkCircleIcon },
];

// dontAsk is selectable but not in the cycle, matching the CLI: it is a
// deliberate choice, not a stop on the way around.
const MODE_CYCLE: AgentPermissionMode[] = [
  "default",
  "acceptEdits",
  "plan",
  "auto",
  "bypassPermissions",
];

function modeLabel(mode: AgentPermissionMode): string {
  return MODE_OPTIONS.find((item) => item.value === mode)?.label ?? "Manual";
}

export function ModeSelect() {
  const dispatch = useAppDispatch();
  const mode =
    useAppSelector((store) => store.session.permissionMode) ?? "default";
  const { mainEditor } = useMainEditor();
  const ideMessenger = useContext(IdeMessengerContext);

  useEffect(() => {
    void ideMessenger.request("permissions/setMode", { mode });
  }, [mode, ideMessenger]);

  const cycleMode = useCallback(() => {
    const index = MODE_CYCLE.indexOf(mode);
    const next =
      index >= 0 ? MODE_CYCLE[(index + 1) % MODE_CYCLE.length] : "default";
    dispatch(setPermissionMode(next));
    if (!document.activeElement?.classList?.contains("ProseMirror")) {
      mainEditor?.commands.focus();
    }
  }, [mode, mainEditor, dispatch]);

  const selectMode = useCallback(
    (newMode: AgentPermissionMode) => {
      if (newMode === mode) {
        return;
      }
      dispatch(setPermissionMode(newMode));
      mainEditor?.commands.focus();
    },
    [mode, mainEditor, dispatch],
  );

  useEffect(() => {
    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.key === "." && (e.metaKey || e.ctrlKey)) {
        e.preventDefault();
        void cycleMode();
      }
    };
    document.addEventListener("keydown", handleKeyDown);
    return () => document.removeEventListener("keydown", handleKeyDown);
  }, [cycleMode]);

  return (
    <Listbox value={mode} onChange={selectMode}>
      <div className="relative">
        <ListboxButton
          variant="agent"
          data-testid="mode-select-button"
          className="agent-pill"
        >
          <span className="text-[13px] leading-none" aria-hidden="true">
            ∞
          </span>
          <span>{modeLabel(mode)}</span>
          <ChevronDownIcon
            className="h-2 w-2 flex-shrink-0"
            aria-hidden="true"
          />
        </ListboxButton>
        <ListboxOptions
          variant="agent"
          className="agent-popover agent-mode-popover"
        >
          {MODE_OPTIONS.map((option) => (
            <ListboxOption
              key={option.value}
              value={option.value}
              variant="agent"
              className="agent-menu-item agent-mode-option"
              data-active={mode === option.value}
            >
              <span className="agent-mode-option-icon" aria-hidden="true">
                <option.Icon className="h-3.5 w-3.5" />
              </span>
              <span className="agent-mode-option-label">{option.label}</span>
              {mode === option.value && (
                <CheckIcon className="agent-mode-check" aria-hidden="true" />
              )}
            </ListboxOption>
          ))}
        </ListboxOptions>
      </div>
    </Listbox>
  );
}
