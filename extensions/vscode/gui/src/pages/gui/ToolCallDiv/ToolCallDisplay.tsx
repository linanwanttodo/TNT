import { Tool, ToolCallState } from "core";
import { useMemo, useState } from "react";
import { useTranslation } from "../../../i18n";
import { ToolCallStatusMessage } from "./ToolCallStatusMessage";

interface ToolCallDisplayProps {
  children: React.ReactNode;
  icon?: React.ReactNode;
  /** Subagent avatar shown instead of the prompt glyph. */
  avatar?: React.ReactNode;
  tool: Tool | undefined;
  toolCallState: ToolCallState;
  historyIndex: number;
}

export function ToolCallDisplay({
  tool,
  toolCallState,
  children,
  avatar,
}: ToolCallDisplayProps) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);

  const command = (toolCallState.parsedArgs as { command?: string })?.command;
  const outputText = useMemo(
    () =>
      (toolCallState.output ?? [])
        .filter((item) => !item.hidden && item.content?.trim())
        .map((item) => item.content)
        .join("\n"),
    [toolCallState.output],
  );
  const previewLine =
    outputText.split("\n").find((line) => line.trim()) ?? outputText;

  return (
    <div className="agent-tool-card" data-open={open}>
      <button
        type="button"
        className="agent-tool-card-head agent-tool-card-toggle"
        aria-expanded={open}
        aria-label={open ? t("tool.collapse") : t("tool.expand")}
        onClick={() => setOpen((value) => !value)}
      >
        {avatar ?? (
          <span className="agent-tool-prompt-icon" aria-hidden="true">
            {">_"}
          </span>
        )}
        {command ? (
          <span className="agent-tool-command">{command}</span>
        ) : (
          <span className="agent-tool-status-text line-clamp-2">
            <ToolCallStatusMessage tool={tool} toolCallState={toolCallState} />
          </span>
        )}
      </button>

      {open ? (
        <div className="agent-tool-card-body">{children}</div>
      ) : (
        previewLine && (
          <button
            type="button"
            className="agent-tool-preview"
            onClick={() => setOpen(true)}
            aria-label={t("tool.expand")}
          >
            {previewLine}
          </button>
        )
      )}
    </div>
  );
}
