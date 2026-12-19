import { CheckIcon, ChevronDownIcon } from "@heroicons/react/24/outline";
import { useCallback, useContext, useEffect } from "react";
import { IdeMessengerContext } from "../../context/IdeMessenger";
import { useAppDispatch, useAppSelector } from "../../redux/hooks";
import { PERMISSION_MODE_CYCLE } from "core/permissions/types";
import {
  AgentPermissionMode,
  setPermissionMode,
} from "../../redux/slices/sessionSlice";
import { useMainEditor } from "../mainInput/TipTapEditor";
import { Listbox, ListboxButton, ListboxOption, ListboxOptions } from "../ui";

// Mode names stay in English in every locale: "Auto" is a mode name, not the
// word automatic, and translating them made two entries read as Manual.
const MODE_OPTIONS: { value: AgentPermissionMode; label: string }[] = [
  { value: "auto", label: "Auto" },
  { value: "default", label: "Manual" },
  { value: "acceptEdits", label: "Accept edits" },
  { value: "plan", label: "Plan" },
  { value: "bypassPermissions", label: "Bypass permissions" },
];

// Same cycle order as the CLI Shift+Tab (core single source of truth).
const MODE_CYCLE: AgentPermissionMode[] = [...PERMISSION_MODE_CYCLE];

function modeLabel(mode: AgentPermissionMode): string {
  return MODE_OPTIONS.find((item) => item.value === mode)?.label ?? "Manual";
}

export function ModeSelect() {
  const dispatch = useAppDispatch();
  const mode =
    useAppSelector((store) => store.session.permissionMode) ?? "auto";
  const sessionId = useAppSelector((store) => store.session.id);
  const { mainEditor } = useMainEditor();
  const ideMessenger = useContext(IdeMessengerContext);

  useEffect(() => {
    void ideMessenger.request("permissions/setMode", { mode, sessionId });
  }, [mode, sessionId, ideMessenger]);

  const cycleMode = useCallback(() => {
    const index = MODE_CYCLE.indexOf(mode);
    const next = MODE_CYCLE[(index + 1) % MODE_CYCLE.length];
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
      // Shift+Tab cycles like the CLI, but only while the panel/composer
      // owns focus — inside the editor Shift+Tab is outdent and must
      // never be stolen. The webview document only receives keys when
      // the panel is focused, so this is panel-scoped by construction.
      if (e.key === "Tab" && e.shiftKey) {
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
          data-testid="mode-select-button"
          className="agent-pill"
          style={{ borderRadius: 10 }}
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
          className="agent-popover agent-mode-popover"
          style={{ minWidth: 0, borderRadius: 10, width: "max-content" }}
        >
          {MODE_OPTIONS.map((option) => (
            <ListboxOption
              key={option.value}
              value={option.value}
              className="agent-menu-item agent-mode-option"
              data-active={mode === option.value}
            >
              <span>{option.label}</span>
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
