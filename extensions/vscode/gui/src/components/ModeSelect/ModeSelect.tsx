import {
  CheckIcon,
  ChevronDownIcon,
  ClipboardDocumentListIcon,
  HandRaisedIcon,
  PencilSquareIcon,
  ShieldExclamationIcon,
  SparklesIcon,
} from "@heroicons/react/24/outline";
import { useCallback, useContext, useEffect, useState } from "react";
import { IdeMessengerContext } from "../../context/IdeMessenger";
import { useAppDispatch, useAppSelector } from "../../redux/hooks";
import {
  AgentPermissionMode,
  setAcpConfigOptions,
  setAcpModes,
  setPermissionMode,
} from "../../redux/slices/sessionSlice";
import { setAcpConfigOption, setAcpMode } from "../modelSelection/acpClient";
import { NATIVE_KERNEL_ID } from "../modelSelection/acpTypes";
import {
  flattenSelectOptions,
  partitionConfigOptions,
} from "../modelSelection/selectorState";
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
];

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
  const sessionId = useAppSelector((store) => store.session.id);
  const kernelId = useAppSelector((store) => store.session.kernelId);
  const acpConfigOptions = useAppSelector(
    (store) => store.session.acpConfigOptions,
  );
  const acpModes = useAppSelector((store) => store.session.acpModes);
  const { mainEditor } = useMainEditor();
  const ideMessenger = useContext(IdeMessengerContext);
  const [error, setError] = useState<string | null>(null);

  const isNative = kernelId === NATIVE_KERNEL_ID;
  // External kernel modes come from its category="mode" config option when
  // it reports one, else from the ACP session modes. Native keeps the
  // built-in permission modes.
  const modeOption = isNative
    ? null
    : partitionConfigOptions(acpConfigOptions).mode;
  const externalOptions = modeOption
    ? flattenSelectOptions(modeOption).map((item) => ({
        value: item.value,
        label: item.name,
      }))
    : (acpModes?.availableModes ?? []).map((item) => ({
        value: item.id,
        label: item.name,
      }));
  const externalValue = modeOption?.currentValue ?? acpModes?.currentModeId;
  const useExternal = !isNative && externalOptions.length > 0;

  useEffect(() => {
    if (isNative) {
      void ideMessenger.request("permissions/setMode", { mode });
    }
  }, [mode, ideMessenger, isNative]);

  const cycleMode = useCallback(() => {
    if (!isNative) {
      return;
    }
    const index = MODE_CYCLE.indexOf(mode);
    const next = MODE_CYCLE[(index + 1) % MODE_CYCLE.length];
    dispatch(setPermissionMode(next));
    if (!document.activeElement?.classList?.contains("ProseMirror")) {
      mainEditor?.commands.focus();
    }
  }, [mode, mainEditor, dispatch, isNative]);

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

  const selectExternalMode = useCallback(
    async (newMode: string) => {
      if (newMode === externalValue) {
        return;
      }
      setError(null);
      try {
        if (modeOption) {
          const { configOptions } = await setAcpConfigOption(
            ideMessenger,
            sessionId,
            modeOption.id,
            newMode,
          );
          dispatch(setAcpConfigOptions(configOptions));
        } else {
          const { modes } = await setAcpMode(ideMessenger, sessionId, newMode);
          dispatch(setAcpModes(modes ?? null));
        }
        mainEditor?.commands.focus();
      } catch (e) {
        // Keep showing the kernel's actual mode; surface the failure.
        setError(e instanceof Error ? e.message : String(e));
      }
    },
    [externalValue, modeOption, ideMessenger, sessionId, dispatch, mainEditor],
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

  if (useExternal) {
    const label =
      externalOptions.find((option) => option.value === externalValue)?.label ??
      externalValue ??
      "";
    return (
      <Listbox
        value={externalValue ?? ""}
        onChange={(value: string) => void selectExternalMode(value)}
      >
        <div className="relative">
          <ListboxButton
            data-testid="mode-select-button"
            className="agent-pill"
            style={{ borderRadius: 10 }}
          >
            <span className="text-[13px] leading-none" aria-hidden="true">
              ∞
            </span>
            <span>{label}</span>
            <ChevronDownIcon
              className="h-2 w-2 flex-shrink-0"
              aria-hidden="true"
            />
          </ListboxButton>
          <ListboxOptions
            className="agent-popover agent-mode-popover"
            style={{ minWidth: 0, borderRadius: 10, width: "max-content" }}
          >
            {externalOptions.map((option) => (
              <ListboxOption
                key={option.value}
                value={option.value}
                className="agent-menu-item agent-mode-option"
                data-active={externalValue === option.value}
              >
                <span>{option.label}</span>
                {externalValue === option.value && (
                  <CheckIcon className="agent-mode-check" aria-hidden="true" />
                )}
              </ListboxOption>
            ))}
            {error && <div className="agent-selector-error">{error}</div>}
          </ListboxOptions>
        </div>
      </Listbox>
    );
  }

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
