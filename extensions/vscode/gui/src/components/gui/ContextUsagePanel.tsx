import { MinusSmallIcon } from "@heroicons/react/24/outline";
import {
  buildContextUsage,
  contextUsageFromHistory,
} from "core/context/contextUsage";
import {
  contextWindowValueError,
  MAX_CONTEXT_WINDOW_TOKENS,
  MIN_CONTEXT_WINDOW_TOKENS,
} from "core/settings/contextWindow";
import { useContext, useEffect, useMemo, useState } from "react";
import { IdeMessengerContext } from "../../context/IdeMessenger";
import { useTranslation } from "../../i18n";
import { useAppSelector } from "../../redux/hooks";
import { selectSelectedChatModel } from "../../redux/slices/configSlice";
import { useCompactConversation } from "../../util/compactConversation";
import {
  setSettingsMirror,
  settingsValueAt,
  useSettingsMirror,
} from "../../util/settingsMirror";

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
    labelKey: "context.systemPrompt",
    className: "agent-context-seg-system",
  },
  {
    key: "tools",
    labelKey: "context.tools",
    className: "agent-context-seg-tools",
  },
  {
    key: "skills",
    labelKey: "context.skills",
    className: "agent-context-seg-skills",
  },
  {
    key: "mcp",
    labelKey: "context.mcp",
    className: "agent-context-seg-mcp",
  },
  {
    key: "conversation",
    labelKey: "context.conversation",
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
  const { t } = useTranslation();
  const contextPercentage = useAppSelector(
    (state) => state.session.contextPercentage,
  );
  const contextUsage = useAppSelector((state) => state.session.contextUsage);
  const breakdown = useAppSelector((state) => state.session.tokenBreakdown);

  if (contextPercentage === undefined && !breakdown && !contextUsage) {
    return null;
  }

  const percent = Math.max(
    0,
    Math.min(
      100,
      Math.round(
        contextUsage && contextUsage.contextWindow > 0
          ? contextUsage.usedPercent
          : (contextPercentage ?? 0) * 100,
      ),
    ),
  );

  return (
    <span className="agent-context-trigger-wrap">
      <button
        type="button"
        className="agent-context-trigger"
        aria-label={t("context.trigger")}
        title={t("context.triggerTitle", { percent })}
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
  const { t } = useTranslation();
  const contextPercentage = useAppSelector(
    (state) => state.session.contextPercentage,
  );
  const contextUsage = useAppSelector((state) => state.session.contextUsage);
  const breakdown = useAppSelector((state) => state.session.tokenBreakdown);
  const history = useAppSelector((state) => state.session.history);
  const selectedModel = useAppSelector(selectSelectedChatModel);
  const engineTurnActive = useAppSelector(
    (state) => state.session.engineTurnActive,
  );
  const compactionLoading = useAppSelector((state) =>
    Object.values(state.session.compactionLoading).some(Boolean),
  );
  const compactConversation = useCompactConversation();
  const [compactError, setCompactError] = useState<string | undefined>(
    undefined,
  );
  const ideMessenger = useContext(IdeMessengerContext);
  const settingsMirror = useSettingsMirror();
  const [windowDraft, setWindowDraft] = useState("");
  const [windowError, setWindowError] = useState<string | undefined>(undefined);
  const [windowSaved, setWindowSaved] = useState(false);

  const modelContextLength =
    (selectedModel as { contextLength?: number } | null)?.contextLength ?? 0;
  const configuredWindow = settingsValueAt(
    settingsMirror.settings,
    "context.contextWindow",
  );

  useEffect(() => {
    if (typeof configuredWindow === "number") {
      setWindowDraft(String(configuredWindow));
    }
  }, [configuredWindow]);

  const report = useMemo(() => {
    if (contextUsage) return contextUsage;
    if (breakdown) {
      const parts =
        breakdown.systemPrompt +
        breakdown.tools +
        breakdown.mcp +
        breakdown.skills +
        breakdown.conversation;
      const overhead = Math.max(0, breakdown.used - parts);
      return buildContextUsage({
        contextWindow: breakdown.contextLength || modelContextLength,
        systemPrompt: breakdown.systemPrompt,
        tools: breakdown.tools,
        mcp: breakdown.mcp,
        skills: breakdown.skills,
        conversation: breakdown.conversation + overhead,
        messageCount: history.length,
      });
    }
    if (history.length > 0) {
      return contextUsageFromHistory({
        history,
        contextWindow: modelContextLength,
      });
    }
    return undefined;
  }, [breakdown, contextUsage, history, modelContextLength]);

  if (
    (settingsMirror.settings.ui as Record<string, unknown> | undefined)
      ?.usageSummary === "never"
  ) {
    return null;
  }

  if (!report && contextPercentage === undefined && !breakdown) {
    return null;
  }

  const contextLength =
    report && report.contextWindow > 0
      ? report.contextWindow
      : (breakdown?.contextLength ?? modelContextLength);
  const used = report?.used ?? (contextLength * (contextPercentage ?? 0)) / 100;
  const percent = Math.max(
    0,
    Math.min(
      100,
      Math.round(
        contextLength > 0
          ? (used / contextLength) * 100
          : (contextPercentage ?? 0) * 100,
      ),
    ),
  );

  const parts = report
    ? {
        systemPrompt: report.systemPrompt,
        tools: report.tools,
        skills: report.skills,
        mcp: report.mcp,
        conversation: report.conversation,
      }
    : {
        systemPrompt: breakdown?.systemPrompt ?? 0,
        tools: breakdown?.tools ?? 0,
        skills: breakdown?.skills ?? 0,
        mcp: breakdown?.mcp ?? 0,
        conversation: breakdown?.conversation ?? 0,
      };
  const segments = SEGMENTS.map((segment) => ({
    ...segment,
    tokens: parts[segment.key] ?? 0,
  })).filter((segment) => segment.tokens > 0);

  const saveWindow = async () => {
    setWindowError(undefined);
    setWindowSaved(false);
    const trimmed = windowDraft.trim();
    if (!trimmed) {
      setWindowError(
        t("context.windowInvalid", {
          min: MIN_CONTEXT_WINDOW_TOKENS,
          max: MAX_CONTEXT_WINDOW_TOKENS,
        }),
      );
      return;
    }
    const value = Number(trimmed);
    if (!Number.isFinite(value) || contextWindowValueError(value)) {
      setWindowError(
        t("context.windowInvalid", {
          min: MIN_CONTEXT_WINDOW_TOKENS,
          max: MAX_CONTEXT_WINDOW_TOKENS,
        }),
      );
      return;
    }
    const result = await ideMessenger.request("settings/update", {
      key: "context.contextWindow",
      value,
      layer: "user",
    });
    if (result.status === "success") {
      setSettingsMirror(
        result.content.settings,
        ["context.contextWindow"],
        result.content.sources,
        result.content.layers,
        result.content.errors ?? [],
      );
      setWindowSaved(true);
    } else {
      setWindowError(result.error || t("context.windowSaveFailed"));
    }
  };

  return (
    <div className="agent-context-panel">
      <div className="agent-context-panel-head">
        <span className="agent-context-panel-title">{t("context.title")}</span>
        <button
          type="button"
          className="agent-context-panel-toggle"
          title={t("context.close")}
          aria-label={t("context.close")}
          onClick={onClose}
        >
          <MinusSmallIcon className="h-3 w-3" />
        </button>
      </div>

      <div className="agent-context-panel-meta">
        <span className="agent-context-panel-percent">
          {t("context.full", { percent })}
        </span>
        {contextLength > 0 && (
          <span className="agent-context-panel-tokens">
            {t("context.tokens", {
              used: formatTokens(used),
              total: formatTokens(contextLength, false),
            })}
          </span>
        )}
      </div>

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

      {report && contextLength > 0 && (
        <div className="agent-context-panel-summary">
          <div className="agent-context-panel-row">
            <span>{t("context.windowLabel")}</span>
            <span className="agent-context-panel-row-value">
              {t("context.windowValue", {
                total: formatTokens(contextLength, false),
              })}
            </span>
          </div>
          <div className="agent-context-panel-row">
            <span>{t("context.remaining")}</span>
            <span className="agent-context-panel-row-value">
              {formatTokens(report.remaining, false)} (
              {report.remainingPercent.toFixed(1)}%)
            </span>
          </div>
          {report.measuredPromptTokens !== undefined && (
            <div className="agent-context-panel-row">
              <span>{t("context.measured")}</span>
              <span className="agent-context-panel-row-value">
                {formatTokens(report.measuredPromptTokens, false)}
              </span>
            </div>
          )}
          {(report.cacheReadTokens !== undefined ||
            report.cacheWriteTokens !== undefined) && (
            <div className="agent-context-panel-row">
              <span>{t("context.cacheHits")}</span>
              <span className="agent-context-panel-row-value">
                {t("context.cacheValue", {
                  read: formatTokens(report.cacheReadTokens ?? 0, false),
                  write: formatTokens(report.cacheWriteTokens ?? 0, false),
                  percent:
                    report.cacheHitRate !== undefined
                      ? (report.cacheHitRate * 100).toFixed(1)
                      : "0.0",
                })}
              </span>
            </div>
          )}
        </div>
      )}

      <div className="agent-context-panel-actions">
        <button
          type="button"
          className="agent-context-compact-button"
          disabled={engineTurnActive || compactionLoading}
          onClick={() => {
            setCompactError(undefined);
            void compactConversation().catch((error: unknown) => {
              setCompactError(
                error instanceof Error ? error.message : String(error),
              );
            });
          }}
        >
          {compactionLoading ? t("context.compacting") : t("context.compact")}
        </button>
        {compactError && (
          <span className="agent-context-compact-error">
            {t("context.compactFailed", { error: compactError })}
          </span>
        )}
      </div>

      {segments.length > 0 && (
        <div className="agent-context-legend">
          {segments.map((segment) => (
            <div className="agent-context-legend-row" key={segment.key}>
              <span
                className={`agent-context-legend-dot ${segment.className}`}
              />
              <span className="agent-context-legend-label">
                {t(segment.labelKey)}
              </span>
              <span className="agent-context-legend-value">
                {formatTokens(segment.tokens, false)}
              </span>
            </div>
          ))}
        </div>
      )}

      <div className="agent-context-window-form">
        <label
          className="agent-context-window-label"
          htmlFor="context-window-input"
        >
          {t("context.windowInput")}
        </label>
        <div className="agent-context-window-controls">
          <input
            id="context-window-input"
            type="number"
            className="agent-context-window-input"
            aria-label={t("context.windowInput")}
            min={MIN_CONTEXT_WINDOW_TOKENS}
            max={MAX_CONTEXT_WINDOW_TOKENS}
            step={1}
            placeholder={t("context.windowPlaceholder")}
            value={windowDraft}
            onChange={(event) => {
              setWindowDraft(event.target.value);
              setWindowSaved(false);
              setWindowError(undefined);
            }}
          />
          <button
            type="button"
            className="agent-context-compact-button"
            onClick={() => void saveWindow()}
          >
            {t("context.windowApply")}
          </button>
        </div>
        {windowSaved && (
          <span className="agent-context-window-saved">
            {t("context.windowSaved")}
          </span>
        )}
        {windowError && (
          <span className="agent-context-compact-error">{windowError}</span>
        )}
      </div>
    </div>
  );
}
