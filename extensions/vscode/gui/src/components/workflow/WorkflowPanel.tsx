import {
  ArrowDownIcon,
  ArrowPathIcon,
  ArrowRightIcon,
  XMarkIcon,
} from "@heroicons/react/24/outline";
import { useContext, useState } from "react";
import { IdeMessengerContext } from "../../context/IdeMessenger";
import { useTranslation } from "../../i18n";
import { useAppDispatch, useAppSelector } from "../../redux/hooks";
import {
  savedWorkflowsReceived,
  setWorkflowPanelOpen,
  stopRequested,
  workflowListFailed,
  workflowListReceived,
} from "../../redux/slices/workflowSlice";
import { useWorkflowDirection } from "./direction";
import { formatDuration, formatTokens } from "./format";
import { summarizeAgents } from "./summary";
import { isTerminalRunStatus, SavedWorkflowInfo } from "./types";
import {
  requestWorkflowList,
  requestWorkflowSavedManage,
  requestWorkflowStart,
  requestWorkflowStop,
} from "./workflowClient";

/**
 * GUI-native equivalent of `/workflows`: this branch has no slash-command
 * channel into the GUI, so the panel (opened from the navbar button) lists
 * runs (stoppable while running) and saved workflows (run with JSON args,
 * delete, promote to global, move to project, view script).
 */
export function WorkflowPanel() {
  const { t } = useTranslation();
  const dispatch = useAppDispatch();
  const ideMessenger = useContext(IdeMessengerContext);
  const workflow = useAppSelector((state) => state.workflow);
  const [direction, setDirection] = useWorkflowDirection();
  const [error, setError] = useState<string | undefined>();
  const [refreshing, setRefreshing] = useState(false);
  const [argsBySaved, setArgsBySaved] = useState<Record<string, string>>({});
  const [scriptView, setScriptView] = useState<
    { key: string; script: string } | undefined
  >();
  // Inline delete confirmation: window.confirm is unavailable in the
  // sandboxed webview (it returns false / is blocked), which made the
  // delete button a dead control.
  const [pendingDeleteKey, setPendingDeleteKey] = useState<
    string | undefined
  >();

  if (!workflow.panelOpen) {
    return null;
  }

  const runs = workflow.runOrder
    .map((id) => workflow.runs[id])
    .filter(Boolean)
    .slice()
    .reverse();

  const runAction = async (action: () => Promise<void>) => {
    setError(undefined);
    try {
      await action();
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    }
  };

  const refresh = () =>
    runAction(async () => {
      setRefreshing(true);
      try {
        const result = await requestWorkflowList(ideMessenger);
        dispatch(
          workflowListReceived({
            runs: result.runs ?? [],
            saved: result.saved ?? [],
          }),
        );
      } catch (e) {
        dispatch(
          workflowListFailed(e instanceof Error ? e.message : String(e)),
        );
        throw e;
      } finally {
        setRefreshing(false);
      }
    });

  const startSaved = (saved: SavedWorkflowInfo) =>
    runAction(async () => {
      const rawArgs = argsBySaved[`${saved.scope}:${saved.name}`]?.trim();
      let args: unknown;
      if (rawArgs) {
        try {
          args = JSON.parse(rawArgs);
        } catch {
          throw new Error(t("workflow.panel.argsInvalid"));
        }
      }
      await requestWorkflowStart(ideMessenger, {
        savedName: saved.name,
        // The row's exact scope: without it the host resolves by name
        // and a project namesake would shadow the global row clicked.
        savedScope: saved.scope,
        args,
      });
      dispatch(setWorkflowPanelOpen(false));
    });

  const manageSaved = (
    action: "delete" | "promote" | "moveToProject" | "read",
    saved: SavedWorkflowInfo,
  ) =>
    runAction(async () => {
      if (action === "delete") {
        setPendingDeleteKey(undefined);
      }
      const result = await requestWorkflowSavedManage(
        ideMessenger,
        action,
        saved.name,
        saved.scope,
      );
      if (result.saved) {
        dispatch(savedWorkflowsReceived(result.saved));
      }
      if (action === "read") {
        setScriptView({
          key: `${saved.scope}:${saved.name}`,
          script: result.script ?? "",
        });
      }
    });

  return (
    <div
      className="agent-workflow-panel"
      role="dialog"
      aria-label={t("workflow.title")}
    >
      <div className="agent-workflow-head">
        <span className="agent-workflow-panel-title">
          {t("workflow.title")}
        </span>
        <span className="agent-workflow-head-spacer" />
        <span
          className="agent-workflow-direction-toggle"
          role="group"
          aria-label={t("workflow.direction")}
        >
          <button
            type="button"
            className="agent-workflow-icon-btn"
            data-open={direction === "horizontal"}
            aria-pressed={direction === "horizontal"}
            aria-label={t("workflow.direction.horizontal")}
            title={t("workflow.direction.horizontal")}
            onClick={() => setDirection("horizontal")}
          >
            <ArrowRightIcon aria-hidden="true" />
          </button>
          <button
            type="button"
            className="agent-workflow-icon-btn"
            data-open={direction === "vertical"}
            aria-pressed={direction === "vertical"}
            aria-label={t("workflow.direction.vertical")}
            title={t("workflow.direction.vertical")}
            onClick={() => setDirection("vertical")}
          >
            <ArrowDownIcon aria-hidden="true" />
          </button>
        </span>
        <button
          type="button"
          className="agent-workflow-icon-btn"
          aria-label={t("workflow.panel.refresh")}
          title={t("workflow.panel.refresh")}
          disabled={refreshing}
          onClick={() => void refresh()}
        >
          <ArrowPathIcon aria-hidden="true" />
        </button>
        <button
          type="button"
          className="agent-workflow-icon-btn"
          aria-label={t("workflow.panel.close")}
          title={t("workflow.panel.close")}
          onClick={() => dispatch(setWorkflowPanelOpen(false))}
        >
          <XMarkIcon aria-hidden="true" />
        </button>
      </div>

      {!workflow.listLoaded && (
        <div className="agent-workflow-muted">
          {t("workflow.panel.loading")}
        </div>
      )}
      {workflow.listError && (
        <div className="agent-workflow-error" role="alert">
          {t("workflow.panel.loadFailed", { error: workflow.listError })}
        </div>
      )}
      {error && (
        <div className="agent-workflow-error" role="alert">
          {t("workflow.actionFailed", { error })}
        </div>
      )}

      <div className="agent-workflow-section-label">
        {t("workflow.panel.runs")}
      </div>
      {runs.length === 0 ? (
        <div className="agent-workflow-muted">{t("workflow.panel.noRuns")}</div>
      ) : (
        <ul className="agent-workflow-panel-list">
          {runs.map((run) => (
            <li key={run.runId} className="agent-workflow-panel-row">
              <span
                className="agent-workflow-phase-dot"
                data-status={
                  run.status === "awaiting_confirmation"
                    ? "pending"
                    : run.status === "running"
                      ? "running"
                      : run.status === "completed"
                        ? "completed"
                        : run.status === "cancelled" ||
                            run.status === "rejected"
                          ? "cancelled"
                          : "failed"
                }
              />
              <span className="agent-workflow-panel-row-main">
                <span className="agent-workflow-panel-row-name">
                  {run.name ?? t("workflow.unnamed")}
                </span>
                <span className="agent-workflow-muted">
                  {(() => {
                    const known = run.agentOrder
                      .map((id) => run.agents[id])
                      .filter(Boolean);
                    const summary = summarizeAgents(known, Date.now());
                    const total = Math.max(run.agentsStarted, summary.total);
                    const settled =
                      known.length > 0
                        ? summary.settled
                        : isTerminalRunStatus(run.status)
                          ? total
                          : 0;
                    const tokens = summary.tokensReported
                      ? summary.tokens
                      : run.usage.promptTokens + run.usage.completionTokens;
                    const segments = [
                      t(`workflow.status.${run.status}`),
                      t("workflow.settledAgents", { settled, total }),
                      formatDuration(
                        (run.finishedAt ?? Date.now()) - run.startedAt,
                      ),
                    ];
                    if (summary.tokensReported || tokens > 0) {
                      segments.push(
                        t("workflow.budgetTokens", {
                          amount: formatTokens(tokens),
                        }),
                      );
                    }
                    return segments.join(" · ");
                  })()}
                </span>
              </span>
              {!isTerminalRunStatus(run.status) && run.status === "running" && (
                <button
                  type="button"
                  className="agent-workflow-btn agent-workflow-btn-danger"
                  disabled={run.stopRequested}
                  onClick={() =>
                    void runAction(async () => {
                      dispatch(stopRequested({ runId: run.runId }));
                      await requestWorkflowStop(ideMessenger, run.runId);
                    })
                  }
                >
                  {run.stopRequested
                    ? t("workflow.stopping")
                    : t("workflow.stop")}
                </button>
              )}
            </li>
          ))}
        </ul>
      )}

      <div className="agent-workflow-section-label">
        {t("workflow.panel.saved")}
      </div>
      {workflow.saved.length === 0 ? (
        <div className="agent-workflow-muted">
          {t("workflow.panel.noSaved")}
        </div>
      ) : (
        <ul className="agent-workflow-panel-list">
          {workflow.saved.map((saved) => {
            const key = `${saved.scope}:${saved.name}`;
            return (
              <li key={key} className="agent-workflow-saved-row">
                <div className="agent-workflow-panel-row">
                  <span className="agent-workflow-panel-row-main">
                    <span className="agent-workflow-panel-row-name">
                      {saved.name}
                      <span className="agent-workflow-scope">
                        {saved.scope === "project"
                          ? t("workflow.panel.scopeProject")
                          : t("workflow.panel.scopeGlobal")}
                      </span>
                    </span>
                    {(saved.description || saved.phases?.length) && (
                      <span className="agent-workflow-muted">
                        {saved.description}
                        {saved.description && saved.phases?.length ? " · " : ""}
                        {saved.phases?.join(" → ")}
                      </span>
                    )}
                  </span>
                </div>
                <div className="agent-workflow-saved-actions">
                  <input
                    className="agent-workflow-args-input"
                    placeholder={t("workflow.panel.argsPlaceholder")}
                    value={argsBySaved[key] ?? ""}
                    onChange={(e) =>
                      setArgsBySaved((current) => ({
                        ...current,
                        [key]: e.target.value,
                      }))
                    }
                    onKeyDown={(e) => e.stopPropagation()}
                  />
                  <button
                    type="button"
                    className="agent-workflow-btn agent-workflow-btn-primary"
                    onClick={() => void startSaved(saved)}
                  >
                    {t("workflow.panel.run")}
                  </button>
                  <button
                    type="button"
                    className="agent-workflow-btn"
                    onClick={() => void manageSaved("read", saved)}
                  >
                    {t("workflow.panel.viewScript")}
                  </button>
                  {saved.scope === "project" ? (
                    <button
                      type="button"
                      className="agent-workflow-btn"
                      onClick={() => void manageSaved("promote", saved)}
                    >
                      {t("workflow.panel.promote")}
                    </button>
                  ) : (
                    <button
                      type="button"
                      className="agent-workflow-btn"
                      onClick={() => void manageSaved("moveToProject", saved)}
                    >
                      {t("workflow.panel.moveToProject")}
                    </button>
                  )}
                  <button
                    type="button"
                    className="agent-workflow-btn agent-workflow-btn-danger"
                    onClick={() => setPendingDeleteKey(key)}
                  >
                    {t("workflow.panel.delete")}
                  </button>
                </div>
                {pendingDeleteKey === key && (
                  <div
                    className="agent-workflow-saved-actions"
                    role="alertdialog"
                    aria-label={t("workflow.panel.deleteConfirm", {
                      name: saved.name,
                    })}
                  >
                    <span className="agent-workflow-muted">
                      {t("workflow.panel.deleteConfirm", { name: saved.name })}
                    </span>
                    <button
                      type="button"
                      className="agent-workflow-btn agent-workflow-btn-danger"
                      onClick={() => void manageSaved("delete", saved)}
                    >
                      {t("workflow.panel.delete")}
                    </button>
                    <button
                      type="button"
                      className="agent-workflow-btn"
                      onClick={() => setPendingDeleteKey(undefined)}
                    >
                      {t("workflow.cancel")}
                    </button>
                  </div>
                )}
                {scriptView?.key === key && (
                  <div className="agent-workflow-script">
                    <pre>{scriptView.script}</pre>
                  </div>
                )}
              </li>
            );
          })}
        </ul>
      )}
    </div>
  );
}
