import { Box, Text } from "ink";
import React from "react";

import { t } from "../../i18n/index.js";
import { formatTokenCount } from "../subagentTree.js";
import { symbols } from "../symbols.js";
import { useTheme } from "../theme/tokens.js";
import { formatDuration } from "../utils/formatDuration.js";
import { sanitizeTerminalText } from "../utils/terminalTextSafety.js";

/**
 * The workflow progress row under the composer input box — deliberately not
 * a panel and not an ordinary subagent row. Ordinary dispatches get the
 * `├─` tree above the composer; a workflow run (the Workflow tool, or a
 * background `/workflow <name>`) gets one bar line per run below the input:
 *
 *   Workflow audit-repo · Verify 3/17 · ██████░░░░ 12/30 · 3 running · 1m 5s · 637.5k tokens
 *
 * The denominator is the agents started so far (queued `agent()` calls have
 * not dispatched yet, so the total is not knowable up front); the numerator
 * is the settled ones, failed included, with failures named separately.
 * When a run settles the bar collapses to a one-line summary that lingers
 * briefly, then leaves the composer clean — `/workflows` keeps the history.
 *
 * This module is presentation plus pure selection/formatting so it can be
 * tested with fixture runs; `WorkflowProgressIndicator` owns the live
 * subscription to the workflow run registry.
 */
export interface WorkflowProgressRun {
  runId: string;
  name: string;
  status: "running" | "completed" | "cancelled" | "failed" | "rejected";
  startedAt: number;
  finishedAt?: number;
  /** Phase the script is in now, when it has declared one. */
  currentPhase?: string;
  /** Agents started in the current phase, when known. */
  phaseAgentsStarted?: number;
  /** Of those, settled (finished + failed). */
  phaseAgentsFinished?: number;
  agentsStarted: number;
  /** Settled agents, finished and failed alike. */
  agentsFinished: number;
  agentsFailed?: number;
  /** Prompt + completion tokens, when any agent has reported usage. */
  tokens?: number;
}

/** Bar cells; the `12/30` beside it is the number the reader can check. */
export const WORKFLOW_PROGRESS_BAR_WIDTH = 10;
/** How long a settled run's one-line summary stays under the composer. */
export const WORKFLOW_SUMMARY_VISIBLE_MS = 30_000;
/** Running runs drawn one per line before the rest aggregate. */
export const MAX_WORKFLOW_PROGRESS_ROWS = 3;
/** Settled summaries drawn at once, newest first. */
export const MAX_WORKFLOW_SUMMARY_ROWS = 2;

export interface WorkflowProgressSelection {
  running: WorkflowProgressRun[];
  /** Running runs past the row cap, folded into one aggregate line. */
  hiddenRunning: WorkflowProgressRun[];
  summaries: WorkflowProgressRun[];
}

/**
 * Splits runs into the rows worth drawing: every running run (oldest first,
 * so a line does not jump when a newer run starts; past the cap the rest
 * aggregate), plus the freshest settled summaries still inside their
 * linger window. Older settled runs draw nothing.
 */
export function selectWorkflowProgressRuns(
  runs: readonly WorkflowProgressRun[],
  now: number,
  options: {
    summaryVisibleMs?: number;
    maxRunningRows?: number;
    maxSummaryRows?: number;
  } = {},
): WorkflowProgressSelection {
  const summaryVisibleMs =
    options.summaryVisibleMs ?? WORKFLOW_SUMMARY_VISIBLE_MS;
  const maxRunningRows = options.maxRunningRows ?? MAX_WORKFLOW_PROGRESS_ROWS;
  const maxSummaryRows = options.maxSummaryRows ?? MAX_WORKFLOW_SUMMARY_ROWS;

  const running = runs
    .filter((run) => run.status === "running")
    .sort((a, b) => a.startedAt - b.startedAt);
  const summaries = runs
    .filter(
      (run) =>
        run.status !== "running" &&
        now - (run.finishedAt ?? run.startedAt) < summaryVisibleMs,
    )
    .sort(
      (a, b) => (b.finishedAt ?? b.startedAt) - (a.finishedAt ?? a.startedAt),
    );

  return {
    running: running.slice(0, maxRunningRows),
    hiddenRunning: running.slice(maxRunningRows),
    summaries: summaries.slice(0, maxSummaryRows),
  };
}

/** Agents dispatched but not yet settled. */
export function workflowRunningAgents(run: WorkflowProgressRun): number {
  return Math.max(0, run.agentsStarted - run.agentsFinished);
}

/**
 * `██████░░░░` for 12 of 30 at the default width. Nothing started yet is an
 * empty bar, not a full one: the run is still warming up.
 */
export function workflowProgressBar(
  finished: number,
  started: number,
  width: number = WORKFLOW_PROGRESS_BAR_WIDTH,
): string {
  const cells = Math.max(0, Math.trunc(width));
  const ratio = started > 0 ? Math.min(1, Math.max(0, finished / started)) : 0;
  const filled = Math.round(ratio * cells);
  return `${"█".repeat(filled)}${"░".repeat(cells - filled)}`;
}

export interface WorkflowProgressLineParts {
  /** `Workflow <name> · <phase> · ` — the label half. */
  prefix: string;
  bar: string;
  /** ` 12/30 · 3 running · 1m 5s` — the counters half. */
  suffix: string;
}

/** The running line, split so the bar can carry its own colour. */
export function workflowProgressLineParts(
  run: WorkflowProgressRun,
  now: number,
): WorkflowProgressLineParts {
  const name = sanitizeTerminalText(run.name) || "workflow";
  const phase = run.currentPhase ? sanitizeTerminalText(run.currentPhase) : "";
  const phaseCounts =
    phase && run.phaseAgentsStarted !== undefined
      ? ` ${run.phaseAgentsFinished ?? 0}/${run.phaseAgentsStarted}`
      : "";
  const parts = [
    `${run.agentsFinished}/${run.agentsStarted}`,
    `${workflowRunningAgents(run)} running`,
  ];
  if (run.agentsFailed) {
    parts.push(t("subagent.tree.failedCount", { count: run.agentsFailed }));
  }
  parts.push(formatDuration(now - run.startedAt));
  // Settled agents' token total; absent until usage is reported, since
  // running agents have no live usage source to estimate from.
  if (run.tokens) {
    parts.push(
      t("subagent.tree.tokens", { count: formatTokenCount(run.tokens) }),
    );
  }
  return {
    prefix: `Workflow ${name}${phase ? ` · ${phase}${phaseCounts}` : ""} · `,
    bar: workflowProgressBar(run.agentsFinished, run.agentsStarted),
    suffix: ` ${parts.join(" · ")}`,
  };
}

export function formatWorkflowProgressLine(
  run: WorkflowProgressRun,
  now: number,
): string {
  const parts = workflowProgressLineParts(run, now);
  return `${parts.prefix}${parts.bar}${parts.suffix}`;
}

/** The aggregate line for running runs past the row cap. */
export function formatWorkflowOverflowLine(
  hiddenRunning: readonly WorkflowProgressRun[],
): string {
  const agents = hiddenRunning.reduce(
    (total, run) => total + workflowRunningAgents(run),
    0,
  );
  return (
    `Workflow · +${hiddenRunning.length} more running` +
    (agents > 0 ? ` · ${agents} agents` : "")
  );
}

function summaryStatusText(run: WorkflowProgressRun): string {
  switch (run.status) {
    case "completed":
      return t("subagent.tree.done");
    case "cancelled":
      return t("subagent.tree.cancelled");
    case "failed":
      return t("subagent.tree.failed");
    default:
      return run.status;
  }
}

/**
 * The one line a settled run collapses to: outcome, wall time, how many
 * agents it started, and the token total when usage was reported.
 */
export function formatWorkflowSummaryLine(run: WorkflowProgressRun): string {
  const icon =
    run.status === "completed"
      ? symbols().check
      : run.status === "cancelled"
        ? "⊘"
        : "✗";
  const name = sanitizeTerminalText(run.name) || "workflow";
  const parts = [
    summaryStatusText(run),
    formatDuration((run.finishedAt ?? run.startedAt) - run.startedAt),
    `${run.agentsStarted} agents`,
  ];
  if (run.agentsFailed) {
    parts.push(t("subagent.tree.failedCount", { count: run.agentsFailed }));
  }
  if (run.tokens) {
    parts.push(
      t("subagent.tree.tokens", { count: formatTokenCount(run.tokens) }),
    );
  }
  return `${icon} Workflow ${name} · ${parts.join(" · ")}`;
}

export interface WorkflowProgressProps {
  runs: readonly WorkflowProgressRun[];
  /** Injectable clock for tests; unset means live `Date.now()`. */
  now?: () => number;
}

const WorkflowProgress: React.FC<WorkflowProgressProps> = ({ runs, now }) => {
  const theme = useTheme();
  const currentTime = now ? now() : Date.now();
  const { running, hiddenRunning, summaries } = selectWorkflowProgressRuns(
    runs,
    currentTime,
  );

  if (running.length === 0 && summaries.length === 0) {
    return null;
  }

  return (
    <Box flexDirection="column" flexShrink={0} paddingLeft={2}>
      {running.map((run) => {
        const parts = workflowProgressLineParts(run, currentTime);
        return (
          <Text key={run.runId} wrap="truncate-end">
            <Text color={theme.accent} bold>
              {parts.prefix}
            </Text>
            <Text color={theme.status.running}>{parts.bar}</Text>
            <Text color={theme.text.secondary}>{parts.suffix}</Text>
          </Text>
        );
      })}
      {hiddenRunning.length > 0 ? (
        <Text wrap="truncate-end" color={theme.text.secondary}>
          {formatWorkflowOverflowLine(hiddenRunning)}
        </Text>
      ) : null}
      {summaries.map((run) => (
        <Text
          key={run.runId}
          wrap="truncate-end"
          color={
            run.status === "completed"
              ? theme.status.success
              : run.status === "cancelled"
                ? theme.text.secondary
                : theme.status.error
          }
        >
          {formatWorkflowSummaryLine(run)}
        </Text>
      ))}
    </Box>
  );
};

export { WorkflowProgress };
