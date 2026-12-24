import { PlusIcon, TrashIcon } from "@heroicons/react/24/outline";
import type { RunRecord, ScheduledTask } from "core/scheduled/store";
import {
  GUI_PERMISSION_MODES,
  type PermissionMode,
} from "core/permissions/types";
import { useContext, useEffect, useMemo, useRef, useState } from "react";
import { IdeMessengerContext } from "../../context/IdeMessenger";
import { useNavigationListener } from "../../hooks/useNavigationListener";
import { useTranslation } from "../../i18n";
import {
  SettingsSelect,
  SettingsSwitch,
} from "../../pages/config/components/SettingsControls";
import {
  buildScheduleTrigger,
  emptyScheduleForm,
  formatLocalDateTime,
  formatRunDuration,
  localTimeZone,
  parseScheduleForm,
  type ScheduleForm,
} from "../../components/scheduled/scheduleUtils";
import {
  ScheduledModelPicker,
  type ModelSelection,
} from "../../components/scheduled/ScheduledModelPicker";

interface TaskForm {
  id?: string;
  name: string;
  prompt: string;
  workspace: string;
  model?: string;
  kernelId?: string;
  permissionMode: PermissionMode;
  timeZone: string;
  missedPolicy: "skip" | "run-once";
  enabled: boolean;
  schedule: ScheduleForm;
}

const WEEKDAYS = [1, 2, 3, 4, 5, 6, 0];

function newTaskForm(): TaskForm {
  return {
    id: undefined,
    name: "",
    prompt: "",
    workspace: "",
    model: undefined,
    kernelId: undefined,
    permissionMode: "auto",
    timeZone: localTimeZone(),
    missedPolicy: "skip",
    enabled: true,
    schedule: emptyScheduleForm(),
  };
}

function formFromTask(task: ScheduledTask): TaskForm {
  return {
    id: task.id,
    name: task.name,
    prompt: task.prompt,
    workspace: task.workspace,
    model: task.model,
    kernelId: task.kernelId,
    permissionMode: task.permissionMode,
    timeZone: task.timeZone || localTimeZone(),
    missedPolicy: task.missedPolicy,
    enabled: task.enabled,
    schedule: parseScheduleForm(task),
  };
}

function modeLabelKey(mode: PermissionMode): string {
  switch (mode) {
    case "default":
      return "scheduled.mode.default";
    case "acceptEdits":
      return "scheduled.mode.acceptEdits";
    case "plan":
      return "scheduled.mode.plan";
    case "auto":
      return "scheduled.mode.auto";
    case "bypassPermissions":
      return "scheduled.mode.bypassPermissions";
    default:
      return "scheduled.mode.auto";
  }
}

function statusLabelKey(status: RunRecord["status"]): string {
  switch (status) {
    case "succeeded":
      return "scheduled.status.succeeded";
    case "failed":
      return "scheduled.status.failed";
    case "running":
      return "scheduled.status.running";
    case "skipped-missed":
      return "scheduled.status.skipped";
  }
}

function summarizeOutput(output?: string): string | undefined {
  if (!output) return undefined;
  const line = output
    .split(/\r?\n/)
    .map((entry) => entry.trim())
    .find(Boolean);
  if (!line) return undefined;
  return line.length > 100 ? `${line.slice(0, 100)}…` : line;
}

export default function ScheduledPage() {
  useNavigationListener();
  const { t, language } = useTranslation();
  const ideMessenger = useContext(IdeMessengerContext);
  const [tasks, setTasks] = useState<ScheduledTask[]>([]);
  const [history, setHistory] = useState<RunRecord[]>([]);
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState<string>();
  const [form, setForm] = useState<TaskForm | null>(null);
  const [saving, setSaving] = useState(false);
  const [formError, setFormError] = useState<string>();
  const [preview, setPreview] = useState<string[]>([]);
  const [previewError, setPreviewError] = useState<string>();
  const [previewLoading, setPreviewLoading] = useState(false);
  const [busyTaskId, setBusyTaskId] = useState<string>();
  const [confirmDeleteId, setConfirmDeleteId] = useState<string>();
  const [expandedRun, setExpandedRun] = useState<string>();
  const previewSeq = useRef(0);

  const refresh = async () => {
    const [taskResult, historyResult] = await Promise.all([
      ideMessenger.request("scheduled/list", undefined),
      ideMessenger.request("scheduled/history", { limit: 50 }),
    ]);
    if (taskResult.status === "error") {
      setLoadError(taskResult.error);
      setLoading(false);
      return;
    }
    setTasks(taskResult.content);
    if (historyResult.status === "success") setHistory(historyResult.content);
    setLoadError(undefined);
    setLoading(false);
  };

  useEffect(() => {
    void refresh();
    const timer = setInterval(() => void refresh(), 5000);
    return () => clearInterval(timer);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const trigger = useMemo(() => {
    if (!form) return undefined;
    return buildScheduleTrigger(form.schedule);
  }, [form]);

  useEffect(() => {
    if (!form || !trigger?.trigger) {
      setPreview([]);
      setPreviewError(undefined);
      return;
    }
    const seq = ++previewSeq.current;
    setPreview([]);
    setPreviewError(undefined);
    setPreviewLoading(true);
    const timer = setTimeout(async () => {
      const result = await ideMessenger.request("scheduled/preview", {
        ...trigger.trigger,
        timeZone: form.timeZone,
        count: 3,
      });
      if (seq !== previewSeq.current) return;
      setPreviewLoading(false);
      if (result.status === "success") {
        setPreview(result.content);
        setPreviewError(undefined);
      } else {
        setPreview([]);
        setPreviewError(result.error);
      }
    }, 180);
    return () => clearTimeout(timer);
  }, [form?.schedule, form?.timeZone, ideMessenger, trigger]);

  const latestRuns = useMemo(() => {
    const map = new Map<string, RunRecord>();
    const running = new Set<string>();
    for (const record of history) {
      if (record.status === "running") {
        running.add(record.taskId);
        continue;
      }
      if (!map.has(record.taskId)) map.set(record.taskId, record);
    }
    return { map, running };
  }, [history]);

  const previewErrorMessage = (code: string | undefined) => {
    switch (code) {
      case "invalidTime":
        return t("scheduled.error.invalidTime");
      case "invalidMinute":
        return t("scheduled.error.invalidMinute");
      case "invalidWeekday":
        return t("scheduled.error.invalidWeekday");
      case "invalidInterval":
        return t("scheduled.error.invalidInterval");
      case "invalidCron":
        return t("scheduled.error.invalidCron");
      default:
        return t("scheduled.error.invalidSchedule");
    }
  };

  const patchForm = (patch: Partial<TaskForm>) => {
    setForm((prev) => (prev ? { ...prev, ...patch } : prev));
    setFormError(undefined);
  };

  const patchSchedule = (patch: Partial<ScheduleForm>) => {
    setForm((prev) =>
      prev ? { ...prev, schedule: { ...prev.schedule, ...patch } } : prev,
    );
    setFormError(undefined);
  };

  const openCreate = () => {
    const workspace = (window as { workspacePaths?: string[] })
      .workspacePaths?.[0];
    const initial = newTaskForm();
    if (workspace) {
      try {
        initial.workspace = decodeURIComponent(
          workspace.replace(/^file:\/\//, ""),
        );
      } catch {
        initial.workspace = workspace;
      }
    }
    setForm(initial);
    setFormError(undefined);
    setPreview([]);
    setPreviewError(undefined);
  };

  const openEdit = (task: ScheduledTask) => {
    setForm(formFromTask(task));
    setFormError(undefined);
    setPreview([]);
    setPreviewError(undefined);
  };

  const saveForm = async () => {
    if (!form) return;
    setFormError(undefined);
    if (!form.name.trim()) {
      setFormError(t("scheduled.error.nameRequired"));
      return;
    }
    if (!form.workspace.trim()) {
      setFormError(t("scheduled.error.workspaceRequired"));
      return;
    }
    if (!form.prompt.trim()) {
      setFormError(t("scheduled.error.promptRequired"));
      return;
    }
    const built = buildScheduleTrigger(form.schedule);
    if (!built.trigger) {
      setFormError(previewErrorMessage(built.error));
      return;
    }
    const checked = await ideMessenger.request("scheduled/preview", {
      ...built.trigger,
      timeZone: form.timeZone,
      count: 3,
    });
    if (checked.status === "error") {
      setFormError(checked.error);
      return;
    }
    setSaving(true);
    const result = await ideMessenger.request("scheduled/upsert", {
      id: form.id,
      name: form.name,
      prompt: form.prompt,
      workspace: form.workspace,
      model: form.model || undefined,
      kernelId: form.kernelId,
      permissionMode: form.permissionMode,
      cron: built.trigger.cron,
      intervalMinutes: built.trigger.intervalMinutes,
      timeZone: form.timeZone,
      missedPolicy: form.missedPolicy,
      enabled: form.enabled,
    });
    setSaving(false);
    if (result.status === "error") {
      setFormError(result.error);
      return;
    }
    setForm(null);
    await refresh();
  };

  const toggleTask = async (task: ScheduledTask) => {
    setBusyTaskId(task.id);
    await ideMessenger.request("scheduled/upsert", {
      ...task,
      enabled: !task.enabled,
    });
    setBusyTaskId(undefined);
    await refresh();
  };

  const runNow = async (task: ScheduledTask) => {
    setBusyTaskId(task.id);
    try {
      await ideMessenger.request("scheduled/runNow", { id: task.id });
    } finally {
      setBusyTaskId(undefined);
      await refresh();
    }
  };

  const deleteTask = async (task: ScheduledTask) => {
    setBusyTaskId(task.id);
    await ideMessenger.request("scheduled/delete", { id: task.id });
    setConfirmDeleteId(undefined);
    setBusyTaskId(undefined);
    if (form?.id === task.id) setForm(null);
    await refresh();
  };

  const workspaceSuggestion =
    (window as { workspacePaths?: string[] }).workspacePaths?.[0] ?? "";

  return (
    <div className="agent-settings-shell">
      <div className="agent-settings-content">
        <div className="agent-settings-content-scroll">
          <div className="agent-settings-page" style={{ maxWidth: 900 }}>
            <div
              style={{
                display: "flex",
                alignItems: "flex-start",
                justifyContent: "space-between",
                gap: 12,
              }}
            >
              <div>
                <h1 className="agent-settings-page-title">
                  {t("scheduled.pageTitle")}
                </h1>
                <p className="agent-settings-hint" style={{ marginTop: 0 }}>
                  {t("scheduled.subtitle")}
                </p>
              </div>
              <button
                type="button"
                className="scheduled-primary-button"
                aria-label={t("scheduled.newTask")}
                onClick={openCreate}
              >
                <PlusIcon className="h-3.5 w-3.5" aria-hidden="true" />
                {t("scheduled.newTask")}
              </button>
            </div>

            {form && (
              <section
                className="scheduled-editor"
                aria-label={
                  form.id ? t("scheduled.editTask") : t("scheduled.newTask")
                }
              >
                <h2 className="agent-settings-heading">
                  {form.id ? t("scheduled.editTask") : t("scheduled.newTask")}
                </h2>
                <div
                  className="agent-settings-group"
                  style={{ padding: 12, gap: 10 }}
                >
                  <label className="scheduled-field">
                    <span className="scheduled-field-label">
                      {t("scheduled.name")}
                    </span>
                    <input
                      aria-label={t("scheduled.name")}
                      className="scheduled-input"
                      placeholder={t("scheduled.namePlaceholder")}
                      value={form.name}
                      onChange={(e) => patchForm({ name: e.target.value })}
                    />
                  </label>

                  <div className="scheduled-field">
                    <span className="scheduled-field-label">
                      {t("scheduled.schedule")}
                    </span>
                    <div className="scheduled-inline">
                      <SettingsSelect
                        label={t("scheduled.scheduleKind")}
                        aria-label={t("scheduled.scheduleKind")}
                        value={form.schedule.kind}
                        onChange={(e) =>
                          patchSchedule({
                            kind: e.target.value as ScheduleForm["kind"],
                          })
                        }
                      >
                        <option value="hourly">
                          {t("scheduled.kind.hourly")}
                        </option>
                        <option value="daily">
                          {t("scheduled.kind.daily")}
                        </option>
                        <option value="weekly">
                          {t("scheduled.kind.weekly")}
                        </option>
                        <option value="custom">
                          {t("scheduled.kind.custom")}
                        </option>
                        <option value="interval">
                          {t("scheduled.kind.interval")}
                        </option>
                      </SettingsSelect>
                      {form.schedule.kind === "hourly" && (
                        <>
                          <span className="agent-settings-hint">
                            {t("scheduled.minute")}
                          </span>
                          <input
                            aria-label={t("scheduled.minute")}
                            className="scheduled-input scheduled-input-sm"
                            type="number"
                            min={0}
                            max={59}
                            value={form.schedule.hourlyMinute}
                            onChange={(e) =>
                              patchSchedule({ hourlyMinute: e.target.value })
                            }
                          />
                        </>
                      )}
                      {form.schedule.kind === "daily" && (
                        <input
                          aria-label={t("scheduled.time")}
                          className="scheduled-input scheduled-input-sm"
                          type="time"
                          value={form.schedule.dailyTime}
                          onChange={(e) =>
                            patchSchedule({ dailyTime: e.target.value })
                          }
                        />
                      )}
                      {form.schedule.kind === "weekly" && (
                        <>
                          <div
                            className="scheduled-weekdays"
                            role="group"
                            aria-label={t("scheduled.weekdays")}
                          >
                            {WEEKDAYS.map((day) => {
                              const checked =
                                form.schedule.weeklyDays.includes(day);
                              return (
                                <button
                                  key={day}
                                  type="button"
                                  className="scheduled-weekday"
                                  aria-pressed={checked}
                                  data-active={checked}
                                  aria-label={t(`scheduled.weekday.${day}`)}
                                  onClick={() =>
                                    patchSchedule({
                                      weeklyDays: checked
                                        ? form.schedule.weeklyDays.filter(
                                            (entry) => entry !== day,
                                          )
                                        : [...form.schedule.weeklyDays, day],
                                    })
                                  }
                                >
                                  {t(`scheduled.weekday.short.${day}`)}
                                </button>
                              );
                            })}
                          </div>
                          <input
                            aria-label={t("scheduled.time")}
                            className="scheduled-input scheduled-input-sm"
                            type="time"
                            value={form.schedule.weeklyTime}
                            onChange={(e) =>
                              patchSchedule({ weeklyTime: e.target.value })
                            }
                          />
                        </>
                      )}
                      {form.schedule.kind === "custom" && (
                        <input
                          aria-label={t("scheduled.cron")}
                          className="scheduled-input"
                          placeholder="*/15 9-17 * * mon-fri"
                          value={form.schedule.cron}
                          onChange={(e) =>
                            patchSchedule({ cron: e.target.value })
                          }
                        />
                      )}
                      {form.schedule.kind === "interval" && (
                        <>
                          <input
                            aria-label={t("scheduled.intervalMinutes")}
                            className="scheduled-input scheduled-input-sm"
                            type="number"
                            min={1}
                            value={form.schedule.intervalMinutes}
                            onChange={(e) =>
                              patchSchedule({
                                intervalMinutes: e.target.value,
                              })
                            }
                          />
                          <span className="agent-settings-hint">
                            {t("scheduled.minutes")}
                          </span>
                        </>
                      )}
                    </div>
                    <span className="agent-settings-hint">
                      {t("scheduled.timeZoneHint", { timeZone: form.timeZone })}
                    </span>
                    <div
                      className="scheduled-preview"
                      aria-live="polite"
                      data-testid="scheduled-preview"
                    >
                      <span className="scheduled-field-label">
                        {t("scheduled.previewTitle")}
                      </span>
                      {previewLoading ? (
                        <span className="agent-settings-hint">
                          {t("scheduled.previewLoading")}
                        </span>
                      ) : previewError ? (
                        <span className="scheduled-error">{previewError}</span>
                      ) : preview.length > 0 ? (
                        <ol className="scheduled-preview-list">
                          {preview.map((iso) => (
                            <li key={iso}>
                              {formatLocalDateTime(iso, language)}
                            </li>
                          ))}
                        </ol>
                      ) : (
                        <span className="agent-settings-hint">
                          {t("scheduled.previewEmpty")}
                        </span>
                      )}
                    </div>
                  </div>

                  <div className="scheduled-grid">
                    <label className="scheduled-field">
                      <span className="scheduled-field-label">
                        {t("scheduled.workspace")}
                      </span>
                      <div className="scheduled-inline">
                        <input
                          aria-label={t("scheduled.workspace")}
                          className="scheduled-input"
                          placeholder={t("scheduled.workspacePlaceholder")}
                          value={form.workspace}
                          onChange={(e) =>
                            patchForm({ workspace: e.target.value })
                          }
                        />
                        {workspaceSuggestion && (
                          <button
                            type="button"
                            className="scheduled-ghost-button"
                            onClick={() => {
                              try {
                                patchForm({
                                  workspace: decodeURIComponent(
                                    workspaceSuggestion.replace(
                                      /^file:\/\//,
                                      "",
                                    ),
                                  ),
                                });
                              } catch {
                                patchForm({ workspace: workspaceSuggestion });
                              }
                            }}
                          >
                            {t("scheduled.useWorkspace")}
                          </button>
                        )}
                      </div>
                    </label>

                    <div className="scheduled-field">
                      <span className="scheduled-field-label">
                        {t("scheduled.model")}
                      </span>
                      <ScheduledModelPicker
                        value={{ model: form.model, kernelId: form.kernelId }}
                        onChange={(selection: ModelSelection) =>
                          patchForm({
                            model: selection.model,
                            kernelId: selection.kernelId,
                          })
                        }
                      />
                    </div>

                    <label className="scheduled-field">
                      <span className="scheduled-field-label">
                        {t("scheduled.permissionMode")}
                      </span>
                      <SettingsSelect
                        label={t("scheduled.permissionMode")}
                        aria-label={t("scheduled.permissionMode")}
                        value={form.permissionMode}
                        onChange={(e) =>
                          patchForm({
                            permissionMode: e.target.value as PermissionMode,
                          })
                        }
                      >
                        {GUI_PERMISSION_MODES.map((mode) => (
                          <option key={mode} value={mode}>
                            {t(modeLabelKey(mode))}
                          </option>
                        ))}
                      </SettingsSelect>
                    </label>

                    <label className="scheduled-field">
                      <span className="scheduled-field-label">
                        {t("scheduled.missedPolicy")}
                      </span>
                      <SettingsSelect
                        label={t("scheduled.missedPolicy")}
                        aria-label={t("scheduled.missedPolicy")}
                        value={form.missedPolicy}
                        onChange={(e) =>
                          patchForm({
                            missedPolicy: e.target.value as "skip" | "run-once",
                          })
                        }
                      >
                        <option value="skip">
                          {t("scheduled.missed.skip")}
                        </option>
                        <option value="run-once">
                          {t("scheduled.missed.runOnce")}
                        </option>
                      </SettingsSelect>
                    </label>
                  </div>

                  <label className="scheduled-field">
                    <span className="scheduled-field-label">
                      {t("scheduled.prompt")}
                    </span>
                    <textarea
                      aria-label={t("scheduled.prompt")}
                      className="scheduled-textarea"
                      placeholder={t("scheduled.promptPlaceholder")}
                      rows={4}
                      value={form.prompt}
                      onChange={(e) => patchForm({ prompt: e.target.value })}
                    />
                  </label>

                  {formError && (
                    <div className="scheduled-error" role="alert">
                      {formError}
                    </div>
                  )}
                  <div
                    className="scheduled-inline"
                    style={{ justifyContent: "flex-end" }}
                  >
                    <button
                      type="button"
                      className="scheduled-ghost-button"
                      onClick={() => setForm(null)}
                    >
                      {t("scheduled.cancel")}
                    </button>
                    <button
                      type="button"
                      className="scheduled-primary-button"
                      disabled={saving}
                      onClick={() => void saveForm()}
                    >
                      {saving ? t("scheduled.saving") : t("scheduled.save")}
                    </button>
                  </div>
                </div>
              </section>
            )}

            <h2 className="agent-settings-heading">
              {t("scheduled.listTitle")}
            </h2>
            {loading ? (
              <p className="agent-settings-hint">{t("scheduled.loading")}</p>
            ) : loadError ? (
              <p className="scheduled-error">{loadError}</p>
            ) : tasks.length === 0 ? (
              <p className="agent-settings-hint">{t("scheduled.empty")}</p>
            ) : (
              <div className="scheduled-list">
                {tasks.map((task) => {
                  const last = latestRuns.map.get(task.id);
                  const running = latestRuns.running.has(task.id);
                  const busy = busyTaskId === task.id;
                  const duration = last
                    ? formatRunDuration(last.startedAt, last.finishedAt)
                    : undefined;
                  return (
                    <article
                      key={task.id}
                      className="scheduled-card"
                      data-testid={`scheduled-task-${task.id}`}
                    >
                      <div className="scheduled-card-header">
                        <div className="scheduled-card-title">
                          <strong>{task.name}</strong>
                          <span className="scheduled-pill">
                            {task.cron
                              ? task.cron
                              : t("scheduled.everyMinutes", {
                                  minutes: task.intervalMinutes ?? 0,
                                })}
                          </span>
                          <span className="scheduled-pill">
                            {t(modeLabelKey(task.permissionMode))}
                          </span>
                        </div>
                        <SettingsSwitch
                          checked={task.enabled}
                          label={
                            task.enabled
                              ? t("scheduled.pause")
                              : t("scheduled.resume")
                          }
                          disabled={busy}
                          onChange={() => void toggleTask(task)}
                        />
                      </div>
                      <p className="scheduled-prompt">{task.prompt}</p>
                      <div className="scheduled-meta">
                        <span>
                          {t("scheduled.nextRun")}:{" "}
                          {task.enabled
                            ? formatLocalDateTime(task.nextRunAt, language)
                            : t("scheduled.paused")}
                        </span>
                        <span>
                          {t("scheduled.lastRun")}:{" "}
                          {formatLocalDateTime(last?.startedAt, language)}
                        </span>
                        {running ? (
                          <span
                            className="scheduled-badge"
                            data-status="running"
                          >
                            {t("scheduled.status.running")}
                          </span>
                        ) : last ? (
                          <span
                            className="scheduled-badge"
                            data-status={last.status}
                          >
                            {t(statusLabelKey(last.status))}
                            {duration
                              ? ` · ${t("scheduled.duration", { duration })}`
                              : ""}
                          </span>
                        ) : (
                          <span className="agent-settings-hint">
                            {t("scheduled.neverRun")}
                          </span>
                        )}
                      </div>
                      <div className="scheduled-meta">
                        <span>
                          {t("scheduled.workspace")}: {task.workspace}
                        </span>
                        {task.model && (
                          <span>
                            {t("scheduled.model")}: {task.model}
                          </span>
                        )}
                      </div>
                      <div className="scheduled-actions">
                        <button
                          type="button"
                          className="scheduled-ghost-button"
                          disabled={busy || running}
                          onClick={() => void runNow(task)}
                        >
                          {t("scheduled.runNow")}
                        </button>
                        <button
                          type="button"
                          className="scheduled-ghost-button"
                          onClick={() => openEdit(task)}
                        >
                          {t("scheduled.edit")}
                        </button>
                        {confirmDeleteId === task.id ? (
                          <>
                            <button
                              type="button"
                              className="scheduled-danger-button"
                              disabled={busy}
                              onClick={() => void deleteTask(task)}
                            >
                              {t("scheduled.confirmDelete")}
                            </button>
                            <button
                              type="button"
                              className="scheduled-ghost-button"
                              onClick={() => setConfirmDeleteId(undefined)}
                            >
                              {t("scheduled.cancel")}
                            </button>
                          </>
                        ) : (
                          <button
                            type="button"
                            className="scheduled-ghost-button"
                            aria-label={t("scheduled.delete")}
                            onClick={() => setConfirmDeleteId(task.id)}
                          >
                            <TrashIcon
                              className="h-3.5 w-3.5"
                              aria-hidden="true"
                            />
                            {t("scheduled.delete")}
                          </button>
                        )}
                      </div>
                    </article>
                  );
                })}
              </div>
            )}

            <h2 className="agent-settings-heading">
              {t("scheduled.historyTitle")}
            </h2>
            {history.length === 0 ? (
              <p className="agent-settings-hint">
                {t("scheduled.historyEmpty")}
              </p>
            ) : (
              <div className="scheduled-history">
                {history.slice(0, 20).map((record, index) => {
                  const key = `${record.taskId}-${record.startedAt}-${index}`;
                  const open = expandedRun === key;
                  const duration = formatRunDuration(
                    record.startedAt,
                    record.finishedAt,
                  );
                  const summary = summarizeOutput(record.outputTail);
                  return (
                    <div key={key} className="scheduled-history-row">
                      <button
                        type="button"
                        className="scheduled-history-summary"
                        aria-expanded={open}
                        onClick={() => setExpandedRun(open ? undefined : key)}
                      >
                        <span
                          className="scheduled-badge"
                          data-status={record.status}
                        >
                          {t(statusLabelKey(record.status))}
                        </span>
                        <strong>{record.taskName}</strong>
                        <span className="agent-settings-hint">
                          {formatLocalDateTime(record.startedAt, language)}
                        </span>
                        {duration && (
                          <span className="agent-settings-hint">
                            {t("scheduled.duration", { duration })}
                          </span>
                        )}
                        {record.error && (
                          <span className="scheduled-error">
                            {record.error}
                          </span>
                        )}
                        {!record.error && summary && (
                          <span className="scheduled-output-summary">
                            {summary}
                          </span>
                        )}
                      </button>
                      {open && (
                        <pre
                          className="scheduled-log"
                          aria-label={t("scheduled.log")}
                        >
                          {record.outputTail?.trim() ||
                            record.error ||
                            t("scheduled.noOutput")}
                        </pre>
                      )}
                    </div>
                  );
                })}
              </div>
            )}
          </div>
        </div>
      </div>
    </div>
  );
}
