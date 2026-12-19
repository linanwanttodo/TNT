import { ChevronDownIcon } from "@heroicons/react/24/outline";
import { useContext, useMemo, useState } from "react";
import { IdeMessengerContext } from "../../context/IdeMessenger";
import { useTranslation } from "../../i18n";
import { useAppDispatch } from "../../redux/hooks";
import {
  confirmResponded,
  savedWorkflowsReceived,
  WorkflowRunState,
} from "../../redux/slices/workflowSlice";
import { parseWorkflowScriptInfo } from "./scriptInfo";
import {
  requestWorkflowConfirmResponse,
  requestWorkflowSavedManage,
} from "./workflowClient";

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
  const [saveName, setSaveName] = useState<string | undefined>();
  const [saveScope, setSaveScope] = useState<"project" | "global">("project");
  const [saveState, setSaveState] = useState<"idle" | "saving" | "saved">(
    "idle",
  );
  // Inline overwrite confirmation (window.confirm is unavailable in
  // the sandboxed webview).
  const [overwritePending, setOverwritePending] = useState(false);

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

  const effectiveSaveName = saveName ?? plan.meta?.name ?? run.name ?? "";
  const saveScript = async (overwrite = false) => {
    const name = effectiveSaveName.trim();
    if (!name || !plan.script) {
      return;
    }
    setSaveState("saving");
    setError(undefined);
    try {
      let result;
      try {
        result = await requestWorkflowSavedManage(
          ideMessenger,
          "save",
          name,
          saveScope,
          { script: plan.script, ...(overwrite ? { overwrite: true } : {}) },
        );
      } catch (e) {
        const message = e instanceof Error ? e.message : String(e);
        if (!overwrite && /already exists/.test(message)) {
          setOverwritePending(true);
          setSaveState("idle");
          return;
        }
        throw e;
      }
      setOverwritePending(false);
      if (result.saved) {
        dispatch(savedWorkflowsReceived(result.saved));
      }
      setSaveState("saved");
    } catch (e) {
      setSaveState("idle");
      setError(e instanceof Error ? e.message : String(e));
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

      {/* Same declaration as the CLI confirm card: dispatches reserve
          budget up front, but one agent beyond the reserved estimate
          can still cross the cap; showing only the amount would imply
          a hard cap. */}
      <p className="agent-workflow-desc">
        {budgetParts.length > 0
          ? t("workflow.budgetOverspendNote")
          : t("workflow.budgetUnsetNote")}
      </p>

      <p className="agent-workflow-desc">{t("workflow.readonlyTools")}</p>

      {plan.script && (
        <div className="agent-workflow-save">
          <input
            className="agent-workflow-args-input"
            aria-label={t("workflow.saveName")}
            placeholder={t("workflow.saveName")}
            value={effectiveSaveName}
            onChange={(e) => {
              setSaveName(e.target.value);
              setSaveState("idle");
            }}
            onKeyDown={(e) => e.stopPropagation()}
          />
          <select
            className="agent-workflow-args-input"
            aria-label={t("workflow.saveScope")}
            value={saveScope}
            onChange={(e) =>
              setSaveScope(e.target.value as "project" | "global")
            }
          >
            <option value="project">{t("workflow.panel.scopeProject")}</option>
            <option value="global">{t("workflow.panel.scopeGlobal")}</option>
          </select>
          <button
            type="button"
            className="agent-workflow-btn"
            disabled={saveState === "saving" || !effectiveSaveName.trim()}
            onClick={() => void saveScript()}
          >
            {saveState === "saved" ? t("workflow.saved") : t("workflow.save")}
          </button>
          {overwritePending && (
            <div
              className="agent-workflow-saved-actions"
              role="alertdialog"
              aria-label={t("workflow.saveOverwriteConfirm", {
                name: effectiveSaveName.trim(),
              })}
            >
              <span className="agent-workflow-muted">
                {t("workflow.saveOverwriteConfirm", {
                  name: effectiveSaveName.trim(),
                })}
              </span>
              <button
                type="button"
                className="agent-workflow-btn agent-workflow-btn-danger"
                disabled={saveState === "saving"}
                onClick={() => void saveScript(true)}
              >
                {t("workflow.overwrite")}
              </button>
              <button
                type="button"
                className="agent-workflow-btn"
                onClick={() => setOverwritePending(false)}
              >
                {t("workflow.cancel")}
              </button>
            </div>
          )}
        </div>
      )}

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
