import { ChevronRightIcon } from "@heroicons/react/24/outline";
import { ChatHistoryItem } from "core";
import { useEffect, useRef, useState } from "react";
import { useTranslation } from "../../../i18n";

interface ThinkingBlockPeekProps {
  content: string;
  redactedThinking?: string;
  index: number;
  prevItem: ChatHistoryItem | null;
  inProgress?: boolean;
  signature?: string;
  tokens?: number;
}

function ThinkingBlockPeek({
  content,
  redactedThinking,
  prevItem,
  inProgress,
}: ThinkingBlockPeekProps) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(!!inProgress);
  const wasInProgress = useRef(!!inProgress);
  const [startTime, setStartTime] = useState<number | null>(null);
  const [elapsedTime, setElapsedTime] = useState<string>("");

  const duplicateRedactedThinkingBlock =
    prevItem &&
    prevItem.message.role === "thinking" &&
    redactedThinking &&
    prevItem.message.redactedThinking;

  useEffect(() => {
    if (inProgress) {
      setStartTime(Date.now());
      setElapsedTime("");
    } else if (startTime) {
      setElapsedTime(`${((Date.now() - startTime) / 1000).toFixed(1)}s`);
    }
  }, [inProgress]);

  useEffect(() => {
    if (inProgress && !wasInProgress.current) {
      setOpen(true);
    } else if (!inProgress && wasInProgress.current) {
      setOpen(false);
    }
    wasInProgress.current = !!inProgress;
  }, [inProgress]);

  if (duplicateRedactedThinkingBlock) {
    return null;
  }

  const title = redactedThinking
    ? t("thinking.redacted")
    : inProgress
      ? t("thinking.thinking")
      : elapsedTime
        ? t("thinking.thoughtFor", { time: elapsedTime })
        : t("thinking.thought");

  return (
    <div className="agent-thinking" data-testid="thinking-block-peek">
      <button
        type="button"
        className="agent-thinking-toggle"
        aria-expanded={open}
        onClick={() => setOpen((value) => !value)}
      >
        <span>{title}</span>
        <ChevronRightIcon
          className={`agent-thinking-chevron ${open ? "agent-thinking-chevron-open" : ""}`}
          aria-hidden="true"
        />
      </button>

      {open && !redactedThinking && (
        <div className="agent-thinking-content">{content}</div>
      )}
    </div>
  );
}

export default ThinkingBlockPeek;
