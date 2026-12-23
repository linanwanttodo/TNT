import { useContext, useState } from "react";
import { IdeMessengerContext } from "../../../context/IdeMessenger";
import { useTranslation } from "../../../i18n";
import {
  setSettingsMirror,
  useSettingsMirror,
} from "../../../util/settingsMirror";

type AdvisorMode = "session" | "model" | "agent";

const MODES: AdvisorMode[] = ["session", "model", "agent"];

function readAdvisor(settings: Record<string, unknown>): {
  mode?: AdvisorMode;
  model?: string;
} {
  const advisor = settings.advisor;
  if (!advisor || typeof advisor !== "object" || Array.isArray(advisor)) {
    return {};
  }
  const record = advisor as Record<string, unknown>;
  const mode =
    record.mode === "session" ||
    record.mode === "model" ||
    record.mode === "agent"
      ? record.mode
      : undefined;
  const model = typeof record.model === "string" ? record.model : undefined;
  return { mode, model };
}

/**
 * Advisor settings: who reviews the work. Writes the advisor section of
 * the unified settings through the same channel as the settings page, so
 * the CLI and the extension read the same values.
 */
export function AdvisorSettingsBlock({
  modelTitles,
}: {
  modelTitles: string[];
}) {
  const { t } = useTranslation();
  const ideMessenger = useContext(IdeMessengerContext);
  const mirror = useSettingsMirror();
  const [error, setError] = useState<string | undefined>();

  const advisor = readAdvisor(mirror.settings);
  const mode = advisor.mode;
  const models = [...modelTitles];
  if (advisor.model && !models.includes(advisor.model)) {
    models.push(advisor.model);
  }

  async function update(key: string, value: unknown): Promise<void> {
    setError(undefined);
    const result = await ideMessenger.request("settings/update", {
      key,
      value,
      layer: "user",
    });
    if (result.status === "success") {
      setSettingsMirror(
        result.content.settings,
        [key],
        result.content.sources,
        result.content.layers,
        result.content.errors ?? [],
      );
    } else {
      setError(t("models.advisor.saveFailed"));
    }
  }

  return (
    <div className="agent-settings-group">
      <div className="agent-settings-row">
        <div className="agent-settings-text">
          <span className="agent-settings-title">
            {t("models.advisor.title")}
          </span>
          <span className="agent-settings-desc">
            {t("models.advisor.desc")}
          </span>
        </div>
        <div className="agent-settings-control">
          <select
            className="agent-settings-select"
            aria-label={t("models.advisor.mode")}
            value={mode ?? ""}
            onChange={(event) => {
              const next = event.target.value;
              void update("advisor.mode", next === "" ? undefined : next);
            }}
          >
            <option value="">{t("models.advisor.modeDefault")}</option>
            <option value="session">{t("models.advisor.modeSession")}</option>
            <option value="model">{t("models.advisor.modeModel")}</option>
            <option value="agent">{t("models.advisor.modeAgent")}</option>
          </select>
        </div>
      </div>

      {mode === "model" && (
        <div className="agent-settings-row">
          <div className="agent-settings-text">
            <span className="agent-settings-title">
              {t("models.advisor.model")}
            </span>
            <span className="agent-settings-desc">
              {modelTitles.length === 0
                ? t("models.advisor.noModels")
                : t("models.advisor.modelDesc")}
            </span>
          </div>
          <div className="agent-settings-control">
            <select
              className="agent-settings-select"
              aria-label={t("models.advisor.model")}
              value={advisor.model ?? ""}
              disabled={modelTitles.length === 0}
              onChange={(event) => {
                const next = event.target.value;
                void update("advisor.model", next === "" ? undefined : next);
              }}
            >
              <option value="">{t("models.advisor.modelNone")}</option>
              {models.map((title) => (
                <option key={title} value={title}>
                  {title}
                </option>
              ))}
            </select>
          </div>
        </div>
      )}

      {error && (
        <div className="agent-settings-row">
          <span className="agent-settings-desc text-error">{error}</span>
        </div>
      )}
    </div>
  );
}
