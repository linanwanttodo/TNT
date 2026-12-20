import { ChevronRightIcon } from "@heroicons/react/24/outline";
import { ToolCallState } from "core";
import { Fragment, useEffect, useState } from "react";
import { getLanguage } from "../../../i18n";
import { EditedFile, editedFileTotals } from "../../../util/collectEditedFiles";
import { getGroupSummaryParts, type ToolGroupThinking } from "./utils";

interface GroupedToolCallHeaderProps {
  toolCallStates: ToolCallState[];
  editedFiles?: EditedFile[];
  thinking?: ToolGroupThinking;
  open: boolean;
  onToggle: () => void;
}

/**
 * One collapsed line for a run of tool calls:
 * `Thought for 3m 36s, read 1 file, ran 20 shell commands · 1 failed`,
 * with the failure count in red so it stays visible while folded.
 */
export function GroupedToolCallHeader({
  toolCallStates,
  editedFiles = [],
  thinking,
  open,
  onToggle,
}: GroupedToolCallHeaderProps) {
  // A streaming thought ticks its duration once a second; the tool counts
  // themselves update whenever the states change.
  const [now, setNow] = useState(() => Date.now());
  const ticking =
    !!thinking?.thinkingActive && thinking.thinkingStartAt != null;
  useEffect(() => {
    if (!ticking) {
      return;
    }
    const timer = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(timer);
  }, [ticking]);

  const parts = getGroupSummaryParts(toolCallStates, thinking, now);
  const main = parts.filter(
    (part) => part.kind === "thinking" || part.kind === "category",
  );
  const tail = parts.filter(
    (part) => part.kind === "failed" || part.kind === "canceled",
  );
  const joiner = getLanguage() === "zh" ? "，" : ", ";
  const totals = editedFileTotals(editedFiles);

  return (
    <button
      type="button"
      className="agent-group-header"
      data-testid="performing-actions"
      aria-expanded={open}
      onClick={onToggle}
    >
      <span>
        {main.map((part, index) => (
          <Fragment key={`${part.kind}-${index}`}>
            {index > 0 ? joiner : null}
            {part.text}
          </Fragment>
        ))}
        {tail.map((part) => (
          <Fragment key={part.kind}>
            {" · "}
            <span
              className={
                part.kind === "failed" ? "agent-group-failed" : undefined
              }
            >
              {part.text}
            </span>
          </Fragment>
        ))}
        {totals.added > 0 ? ` +${totals.added}` : null}
        {totals.removed > 0 ? ` -${totals.removed}` : null}
      </span>
      <ChevronRightIcon
        className={`agent-group-chevron ${open ? "agent-group-chevron-open" : ""}`}
        aria-hidden="true"
      />
    </button>
  );
}
