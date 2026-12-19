import { ChevronDownIcon } from "@heroicons/react/24/outline";
import { useContext, useMemo, useState } from "react";
import { IdeMessengerContext } from "../../context/IdeMessenger";
import { useTranslation } from "../../i18n";
import { useAppDispatch } from "../../redux/hooks";
import {
  confirmResponded,
  WorkflowRunState,
} from "../../redux/slices/workflowSlice";
import { parseWorkflowScriptInfo } from "./scriptInfo";
import { requestWorkflowConfirmResponse } from "./workflowClient";

/**
 * Confirmation gate card: shows exactly what the host plan declares
 * (meta phases, limits, script) plus roles/models that literally appear
 * in the script. Anything not declared is shown as unset/default rather
 * than invented.
 */
export function WorkflowConfirmCard({ run }: { run: WorkflowRunState }) {
  const { t } = useTranslation();
  const dispatch = useAppDispatch();
  const ideMessenger = useContext(IdeMessengerContext);
  const [scriptOpen, setScriptOpen] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | undefined>();

  const plan = run.plan;
  const script = plan?.script ?? plan?.scriptPreview ?? "";
  const info = useMemo(() => parseWorkflowScriptInfo(script), [script]);

  if (!plan) {
    return null;
  }

  const phases = plan.meta?.phases ?? run.phases.map((p) => p.title);
  const budgetParts: string[] = [];
  if (plan.limits.budgetUsd !== undefined) {
    budgetParts.push(
      t("workflow.budgetUsd", { amount: plan.limits.budgetUsd }),
    );
  }
  if (plan.limits.budgetTokens !== undefined) {
    budgetParts.push(
      t("workflow.budgetTokens", {
        amount: plan.limits.budgetTokens.toLocaleString(),
      }),
    );
  }

  const respond = async (approved: boolean) => {
    setBusy(true);
    setError(undefined);
    try {
      await requestWorkflowConfirmResponse(ideMessenger, run.runId, approved);
      dispatch(confirmResponded({ runId: run.runId, approved }));
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(false);
    }
  };

  return (
    <div
      className="agent-workflow-card agent-workflow-confirm"
      data-run-id={run.runId}
    >
      <div className="agent-workflow-head">
        <span className="agent-workflow-kind">{t("workflow.title")}</span>
        <span className="agent-workflow-status" data-status={run.status}>
          {t(`workflow.status.${run.status}`)}
        </span>
      </div>
      <div className="agent-workflow-title">
        {plan.meta?.name ?? run.name ?? t("workflow.unnamed")}
      </div>
      <div className="agent-workflow-subtitle">
        {t("workflow.confirmTitle")}
      </div>
      {plan.meta?.description && (
        <p className="agent-workflow-desc">{plan.meta.description}</p>
      )}

      <div className="agent-workflow-section-label">{t("workflow.phases")}</div>
      {phases.length === 0 ? (
        <div className="agent-workflow-muted">{t("workflow.noPhases")}</div>
      ) : (
        <ol className="agent-workflow-phase-list">
          {phases.map((title) => {
            const roles = info.rolesByPhase[title] ?? [];
            const models = info.modelsByPhase[title] ?? [];
            return (
              <li key={title} className="agent-workflow-phase-row">
                <span
                  className="agent-workflow-phase-dot"
                  data-status="pending"
                />
                <span className="agent-workflow-phase-name">{title}</span>
                {roles.length > 0 && (
                  <span className="agent-workflow-phase-roles">
                    {t("workflow.roles")}: {roles.join(", ")}
                  </span>
                )}
                {models.length > 0 && (
                  <span className="agent-workflow-phase-roles">
                    {models.join(", ")}
                  </span>
                )}
              </li>
            );
          })}
        </ol>
      )}
      {info.agentTypes.length > 0 &&
        phases.every((title) => !info.rolesByPhase[title]?.length) && (
          <div className="agent-workflow-muted">
            {t("workflow.roles")}: {info.agentTypes.join(", ")}
          </div>
        )}

      <dl className="agent-workflow-meta-grid">
        <div>
          <dt>{t("workflow.subagentModel")}</dt>
          <dd>
            {info.models.length > 0
              ? info.models.join(", ")
              : t("workflow.modelDefault")}
          </dd>
        </div>
        <div>
          <dt>{t("workflow.maxConcurrency")}</dt>
          <dd>{plan.limits.concurrency}</dd>
        </div>
        <div>
          <dt>{t("workflow.maxAgents")}</dt>
          <dd>{plan.limits.maxAgents}</dd>
        </div>
        <div>
          <dt>{t("workflow.budget")}</dt>
          <dd>
            {budgetParts.length > 0
              ? budgetParts.join(" · ")
              : t("workflow.budgetUnset")}
          </dd>
        </div>
      </dl>

      <button
        type="button"
        className="agent-workflow-script-toggle"
        aria-expanded={scriptOpen}
        onClick={() => setScriptOpen((v) => !v)}
      >
        <ChevronDownIcon
          className="agent-workflow-chevron"
          data-open={scriptOpen}
          aria-hidden="true"
        />
        {scriptOpen ? t("workflow.hideScript") : t("workflow.viewScript")}
      </button>
      {scriptOpen && (
        <div className="agent-workflow-script">
          {!plan.script && (
            <div className="agent-workflow-muted">
              {t("workflow.scriptPreviewOnly")}
            </div>
          )}
          <pre>{script}</pre>
        </div>
      )}

      {error && (
        <div className="agent-workflow-error" role="alert">
          {t("workflow.actionFailed", { error })}
        </div>
      )}

      <div className="agent-workflow-actions">
        <button
          type="button"
          className="agent-workflow-btn agent-workflow-btn-primary"
          disabled={busy}
          onClick={() => void respond(true)}
        >
          {t("workflow.approve")}
        </button>
        <button
          type="button"
          className="agent-workflow-btn"
          disabled={busy}
          onClick={() => void respond(false)}
        >
          {t("workflow.reject")}
        </button>
      </div>
    </div>
  );
}
