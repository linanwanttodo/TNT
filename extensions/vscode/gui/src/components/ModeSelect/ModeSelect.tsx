import {
  BugAntIcon,
  ChatBubbleLeftIcon,
  CheckIcon,
  ChevronDownIcon,
  MapIcon,
  SparklesIcon,
  Squares2X2Icon,
} from "@heroicons/react/24/outline";
import { MessageModes } from "core";
import { useCallback, useEffect, useMemo } from "react";
import { useAppDispatch, useAppSelector } from "../../redux/hooks";
import { setMode } from "../../redux/slices/sessionSlice";
import { getMetaKeyLabel } from "../../util";
import { useMainEditor } from "../mainInput/TipTapEditor";
import { Listbox, ListboxButton, ListboxOption, ListboxOptions } from "../ui";

const MODE_OPTIONS: {
  value: MessageModes;
  label: string;
  description: string;
  icon: typeof SparklesIcon;
}[] = [
  {
    value: "agent",
    label: "Agent",
    description: "Plan, search, build anything",
    icon: SparklesIcon,
  },
  {
    value: "plan",
    label: "Plan",
    description: "Design an implementation plan",
    icon: MapIcon,
  },
  {
    value: "debug",
    label: "Debug",
    description: "Find and fix problems",
    icon: BugAntIcon,
  },
  {
    value: "multitask",
    label: "Multitask",
    description: "Run multiple tasks in parallel",
    icon: Squares2X2Icon,
  },
  {
    value: "chat",
    label: "Ask",
    description: "Ask questions about your codebase",
    icon: ChatBubbleLeftIcon,
  },
];

function modeLabel(mode: MessageModes): string {
  return MODE_OPTIONS.find((option) => option.value === mode)?.label ?? "Agent";
}

export function ModeSelect() {
  const dispatch = useAppDispatch();
  const mode = useAppSelector((store) => store.session.mode);
  const { mainEditor } = useMainEditor();
  const metaKeyLabel = useMemo(() => getMetaKeyLabel(), []);

  const cycleMode = useCallback(() => {
    const index = MODE_OPTIONS.findIndex((option) => option.value === mode);
    const next = MODE_OPTIONS[(index + 1) % MODE_OPTIONS.length];
    dispatch(setMode(next.value));
    if (!document.activeElement?.classList?.contains("ProseMirror")) {
      mainEditor?.commands.focus();
    }
  }, [mode, mainEditor, dispatch]);

  const selectMode = useCallback(
    (newMode: MessageModes) => {
      if (newMode === mode) {
        return;
      }
      dispatch(setMode(newMode));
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
        <ListboxButton data-testid="mode-select-button" className="agent-pill">
          <span className="text-[15px] leading-none" aria-hidden="true">
            ∞
          </span>
          <span className="hidden sm:block">{modeLabel(mode)}</span>
          <ChevronDownIcon
            className="h-2 w-2 flex-shrink-0"
            aria-hidden="true"
          />
        </ListboxButton>
        <ListboxOptions className="agent-popover w-[190px]">
          {MODE_OPTIONS.map((option) => (
            <ListboxOption
              key={option.value}
              value={option.value}
              className="agent-menu-item"
              data-active={mode === option.value}
            >
              <span className="flex min-w-0 flex-col">
                <span className="flex items-center gap-2">
                  <option.icon className="h-3 w-3 flex-shrink-0" />
                  {option.label}
                </span>
                <span className="agent-menu-desc">{option.description}</span>
              </span>
              {mode === option.value && (
                <CheckIcon className="h-3 w-3 flex-shrink-0" />
              )}
            </ListboxOption>
          ))}
          <div className="agent-menu-heading">
            {`${metaKeyLabel} . for next mode`}
          </div>
        </ListboxOptions>
      </div>
    </Listbox>
  );
}
