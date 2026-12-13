import { ChevronDownIcon, MinusSmallIcon } from "@heroicons/react/24/outline";
import { useState } from "react";
import { useAppSelector } from "../../redux/hooks";
import { selectSelectedChatModel } from "../../redux/slices/configSlice";
import { getLocalStorage, setLocalStorage } from "../../util/localStorage";

function trimDecimal(value: number): string {
  return Number.isInteger(value) ? `${value}` : value.toFixed(1);
}

function formatTokens(value: number, approximate = true): string {
  const prefix = approximate ? "~" : "";
  if (value >= 1_000_000) {
    return `${prefix}${trimDecimal(value / 1_000_000)}M`;
  }
  if (value >= 1000) {
    return `${prefix}${trimDecimal(value / 1000)}K`;
  }
  return `${prefix}${Math.round(value)}`;
}

const SEGMENTS = [
  {
    key: "systemPrompt",
    label: "System prompt",
    className: "agent-context-seg-system",
  },
  {
    key: "tools",
    label: "Tool definitions",
    className: "agent-context-seg-tools",
  },
  { key: "skills", label: "Skills", className: "agent-context-seg-skills" },
  {
    key: "mcp",
    label: "MCP & dynamic tools",
    className: "agent-context-seg-mcp",
  },
  {
    key: "conversation",
    label: "Conversation",
    className: "agent-context-seg-conversation",
  },
] as const;

export function ContextUsageButton({
  open,
  onToggle,
}: {
  open: boolean;
  onToggle: () => void;
}) {
  const contextPercentage = useAppSelector(
    (state) => state.session.contextPercentage,
  );
  const breakdown = useAppSelector((state) => state.session.tokenBreakdown);

  if (contextPercentage === undefined && !breakdown) {
    return null;
  }

  const percent = Math.max(
    0,
    Math.min(100, Math.round((contextPercentage ?? 0) * 100)),
  );

  return (
    <span className="agent-context-trigger-wrap">
      <button
        type="button"
        className="agent-context-trigger"
        aria-label="Context usage"
        title={`${percent}% of the context window used`}
        data-open={open}
        onClick={onToggle}
      >
        <svg
          viewBox="0 0 20 20"
          className="agent-context-ring"
          aria-hidden="true"
        >
          <circle
            cx="10"
            cy="10"
            r="8"
            pathLength={100}
            className="agent-context-ring-track"
          />
          <circle
            cx="10"
            cy="10"
            r="8"
            pathLength={100}
            className="agent-context-ring-fill"
            style={{ strokeDasharray: `${percent} ${100 - percent}` }}
          />
        </svg>
      </button>
    </span>
  );
}

export function ContextUsagePanel({ onClose }: { onClose?: () => void }) {
  const contextPercentage = useAppSelector(
    (state) => state.session.contextPercentage,
  );
  const breakdown = useAppSelector((state) => state.session.tokenBreakdown);
  const selectedModel = useAppSelector(selectSelectedChatModel);
  const [collapsed, setCollapsed] = useState(
    () => getLocalStorage("contextUsageCollapsed") ?? false,
  );

  if (getLocalStorage("agentSettingsPrefs")?.usageSummary === "never") {
    return null;
  }

  if (contextPercentage === undefined && !breakdown) {
    return null;
  }

  const percent = Math.max(
    0,
    Math.min(100, Math.round((contextPercentage ?? 0) * 100)),
  );
  const contextLength =
    breakdown?.contextLength ??
    (selectedModel as { contextLength?: number } | null)?.contextLength ??
    0;
  const used = breakdown?.used ?? (contextLength * percent) / 100;

  const toggle = () => {
    const next = !collapsed;
    setCollapsed(next);
    setLocalStorage("contextUsageCollapsed", next);
  };

  const segments = SEGMENTS.map((segment) => ({
    ...segment,
    tokens: breakdown?.[segment.key] ?? 0,
  })).filter((segment) => segment.tokens > 0);

  return (
    <div className="agent-context-panel" data-collapsed={collapsed}>
      <div className="agent-context-panel-head">
        <span className="agent-context-panel-title">Context Usage</span>
        <button
          type="button"
          className="agent-context-panel-toggle"
          title={
            onClose
              ? "Close context usage"
              : collapsed
                ? "Expand context usage"
                : "Collapse context usage"
          }
          aria-label={
            onClose
              ? "Close context usage"
              : collapsed
                ? "Expand context usage"
                : "Collapse context usage"
          }
          onClick={onClose ?? toggle}
        >
          {collapsed ? (
            <ChevronDownIcon className="h-3 w-3" />
          ) : (
            <MinusSmallIcon className="h-3 w-3" />
          )}
        </button>
      </div>

      <div className="agent-context-panel-meta">
        <span className="agent-context-panel-percent">{percent}% Full</span>
        {contextLength > 0 && (
          <span className="agent-context-panel-tokens">
            {formatTokens(used)} / {formatTokens(contextLength, false)} Tokens
          </span>
        )}
      </div>

      {!collapsed && (
        <>
          <div className="agent-context-bar-track">
            {segments.map((segment) => (
              <span
                key={segment.key}
                className={`agent-context-seg ${segment.className}`}
                style={{
                  width: `${contextLength > 0 ? (segment.tokens / contextLength) * 100 : 0}%`,
                }}
              />
            ))}
          </div>
          {segments.length > 0 && (
            <div className="agent-context-legend">
              {segments.map((segment) => (
                <div className="agent-context-legend-row" key={segment.key}>
                  <span
                    className={`agent-context-legend-dot ${segment.className}`}
                  />
                  <span className="agent-context-legend-label">
                    {segment.label}
                  </span>
                  <span className="agent-context-legend-value">
                    {formatTokens(segment.tokens, false)}
                  </span>
                </div>
              ))}
            </div>
          )}
        </>
      )}
    </div>
  );
}
