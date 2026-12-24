import {
  buildContextUsage,
  contextUsageFromHistory,
} from "core/context/contextUsage.js";
import { getContextUsage } from "core/context/contextUsageStore.js";
import { t } from "core/i18n/index.js";
import {
  contextWindowValueError,
  MAX_CONTEXT_WINDOW_TOKENS,
  MIN_CONTEXT_WINDOW_TOKENS,
} from "core/settings/contextWindow.js";
import { getUserSettingsPath } from "core/settings/settingsFiles.js";

import { services } from "../../../services/index.js";
import { getCurrentSession, getSessionUsage } from "../../../session/index.js";
import { getModelContextLimit } from "../../../utils/tokenizer.js";
import { compactTokenCount } from "../../utils/contextUsageLine.js";
import type { SlashCommandResult } from "../types.js";

import type { ManagementDeps } from "./managementHelpers.js";

export function formatContextTokens(value: number): string {
  return String(Math.round(value)).replace(/\B(?=(\d{3})+(?!\d))/g, ",");
}

export function parseContextWindowArgument(args: string[]): {
  value?: number;
  problem?: string;
} {
  const raw = args
    .filter(
      (arg) => arg.toLowerCase() !== "set" && arg.toLowerCase() !== "window",
    )
    .join(" ")
    .trim();
  if (!raw) {
    return { problem: t("context.usage") };
  }
  const numeric = Number(raw);
  if (!Number.isFinite(numeric)) {
    return {
      problem: t("context.invalidWindow", {
        min: MIN_CONTEXT_WINDOW_TOKENS,
        max: MAX_CONTEXT_WINDOW_TOKENS,
        raw: JSON.stringify(raw),
      }),
    };
  }
  const problem = contextWindowValueError(numeric);
  if (problem) {
    return { problem: t("context.windowProblem", { problem }) };
  }
  return { value: numeric };
}

export function reportContextUsage(
  session: ReturnType<typeof getCurrentSession>,
  limit: number | undefined,
  deps: ManagementDeps,
): SlashCommandResult {
  const usage = getSessionUsage();
  const snapshot = getContextUsage(session.sessionId);
  const report = snapshot
    ? buildContextUsage({
        ...snapshot,
        contextWindow: limit ?? snapshot.contextWindow,
        messageCount: session.history.length,
      })
    : contextUsageFromHistory({
        history: session.history,
        contextWindow: limit,
      });

  const lines: string[] = [];
  if (report.contextWindow > 0) {
    lines.push(
      t("context.window", {
        tokens: compactTokenCount(report.contextWindow),
        exact: formatContextTokens(report.contextWindow),
      }),
    );
  }
  if (usage.promptTokens > 0 || report.measuredPromptTokens) {
    const measured = report.measuredPromptTokens ?? usage.promptTokens;
    lines.push(
      t("context.measured", {
        tokens: compactTokenCount(measured),
        of:
          report.contextWindow > 0
            ? t("context.of", {
                limit: compactTokenCount(report.contextWindow),
                percent: ((measured / report.contextWindow) * 100).toFixed(1),
              })
            : "",
      }),
    );
  }
  lines.push(
    t("context.history", {
      tokens: compactTokenCount(report.used),
      items: session.history.length,
      of:
        report.contextWindow > 0
          ? t("context.of", {
              limit: compactTokenCount(report.contextWindow),
              percent: report.usedPercent.toFixed(1),
            })
          : "",
    }),
  );
  lines.push(
    t("context.systemPrompt", {
      tokens: compactTokenCount(report.systemPrompt),
    }),
    t("context.toolDefs", { tokens: compactTokenCount(report.tools) }),
    t("context.conversation", {
      tokens: compactTokenCount(report.conversation),
      items: session.history.length,
    }),
  );
  if (report.contextWindow > 0) {
    lines.push(
      t("context.remaining", {
        tokens: compactTokenCount(report.remaining),
        percent: report.remainingPercent.toFixed(1),
      }),
    );
  }
  const cacheRead =
    report.cacheReadTokens ?? usage.promptTokensDetails?.cachedTokens;
  const cacheWrite =
    report.cacheWriteTokens ?? usage.promptTokensDetails?.cacheWriteTokens;
  if ((cacheRead ?? 0) > 0 || (cacheWrite ?? 0) > 0) {
    lines.push(
      t("context.cache", {
        read: compactTokenCount(cacheRead ?? 0),
        write: compactTokenCount(cacheWrite ?? 0),
        hit:
          report.cacheHitRate === undefined
            ? ""
            : t("context.cacheHit", {
                percent: (report.cacheHitRate * 100).toFixed(1),
              }),
      }),
    );
  }
  if (usage.completionTokens > 0) {
    lines.push(
      t("context.output", {
        tokens: compactTokenCount(usage.completionTokens),
      }),
    );
  }
  const file = getUserSettingsPath(deps.homeDir);
  lines.push(
    t("context.hint"),
    t("context.windowHint", {
      min: MIN_CONTEXT_WINDOW_TOKENS,
      max: MAX_CONTEXT_WINDOW_TOKENS,
      file,
    }),
  );
  return { output: lines.join("\n"), localOnly: true };
}

export function resolveContextLimit(): number | undefined {
  const model = services.model?.getState().model as
    Parameters<typeof getModelContextLimit>[0] | null | undefined;
  return model ? getModelContextLimit(model) : undefined;
}
