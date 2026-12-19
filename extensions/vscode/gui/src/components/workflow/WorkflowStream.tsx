import { Squares2X2Icon, XMarkIcon } from "@heroicons/react/24/outline";
import { useTranslation } from "../../i18n";
import { useAppDispatch, useAppSelector } from "../../redux/hooks";
import {
  dismissNotice,
  setWorkflowPanelOpen,
  WorkflowNotice,
} from "../../redux/slices/workflowSlice";
import { formatCostUsd, formatDuration, formatTokens } from "./format";
import { isTerminalRunStatus } from "./types";
import { WorkflowConfirmCard } from "./WorkflowConfirmCard";
import { WorkflowRunCard } from "./WorkflowRunCard";

/** Navbar entry point for the workflows panel (the `/workflows` equivalent). */
export function WorkflowEntryButton() {
  const { t } = useTranslation();
  const dispatch = useAppDispatch();
  const panelOpen = useAppSelector((state) => state.workflow.panelOpen);
  const activeCount = useAppSelector(
    (state) =>
      Object.values(state.workflow.runs).filter(
        (run) => !isTerminalRunStatus(run.status),
      ).length,
  );
  return (
    <button
      type="button"
      className="agent-icon-btn agent-workflow-entry"
      data-open={panelOpen}
      aria-label={t("workflow.title")}
      title={t("workflow.title")}
      onClick={() => dispatch(setWorkflowPanelOpen(!panelOpen))}
    >
      <Squares2X2Icon className="h-4 w-4" aria-hidden="true" />
      {activeCount > 0 && (
        <span className="agent-workflow-entry-badge">{activeCount}</span>
      )}
    </button>
  );
}

function WorkflowNoticeRow({ notice }: { notice: WorkflowNotice }) {
  const { t } = useTranslation();
  const dispatch = useAppDispatch();
  const name = notice.name ?? t("workflow.unnamed");
  const headline =
    notice.status === "completed"
      ? t("workflow.notice.completed", { name })
      : notice.status === "failed"
        ? t("workflow.notice.failed", { name })
        : notice.status === "cancelled"
          ? t("workflow.notice.cancelled", { name })
          : t("workflow.notice.rejected", { name });
  return (
    <div className="agent-workflow-notice" data-status={notice.status}>
      <span
        className="agent-workflow-phase-dot"
        data-status={
          notice.status === "completed"
            ? "completed"
            : notice.status === "failed"
              ? "failed"
              : "cancelled"
        }
      />
      <span className="agent-workflow-notice-main">
        <span className="agent-workflow-notice-title">{headline}</span>
        <span className="agent-workflow-muted">
          {t("workflow.elapsed", {
            duration: formatDuration(notice.durationMs),
          })}
          {" · "}
          {t("workflow.summaryLine", {
            agents: notice.agentsStarted,
            phases: notice.phaseCount,
            tokens: formatTokens(notice.promptTokens + notice.completionTokens),
          })}
          {notice.costUsd > 0 &&
            ` · ${t("workflow.cost", { amount: formatCostUsd(notice.costUsd) })}`}
        </span>
        {notice.resultPreview && (
          <span className="agent-workflow-notice-preview">
            {notice.resultPreview}
          </span>
        )}
        {notice.error && (
          <span className="agent-workflow-error">{notice.error}</span>
        )}
      </span>
      <button
        type="button"
        className="agent-workflow-icon-btn"
        aria-label={t("workflow.dismiss")}
        title={t("workflow.dismiss")}
        onClick={() => dispatch(dismissNotice({ id: notice.id }))}
      >
        <XMarkIcon aria-hidden="true" />
      </button>
    </div>
  );
}

/**
 * Chat-stream integration: pending confirm cards first, then run timeline
 * cards, then local completion notices. Notices are GUI-only rows — they
 * are not session history and never enter the model context.
 */
export function WorkflowStream() {
  const workflow = useAppSelector((state) => state.workflow);
  const confirmRuns = workflow.confirmQueue
    .map((id) => workflow.runs[id])
    .filter((run) => run && run.status === "awaiting_confirmation" && run.plan);
  const confirmIds = new Set(confirmRuns.map((run) => run.runId));
  const runCards = workflow.runOrder
    .map((id) => workflow.runs[id])
    .filter(
      (run) =>
        run &&
        !run.dismissed &&
        !confirmIds.has(run.runId) &&
        // Rejected runs settle via the notice/queue removal; showing an
        // empty timeline for them adds noise.
        run.status !== "rejected",
    );

  if (
    confirmRuns.length === 0 &&
    runCards.length === 0 &&
    workflow.notices.length === 0
  ) {
    return null;
  }

  return (
    <div className="agent-workflow-stream">
      {confirmRuns.map((run) => (
        <WorkflowConfirmCard key={run.runId} run={run} />
      ))}
      {runCards.map((run) => (
        <WorkflowRunCard key={run.runId} run={run} />
      ))}
      {workflow.notices.map((notice) => (
        <WorkflowNoticeRow key={notice.id} notice={notice} />
      ))}
    </div>
  );
}
