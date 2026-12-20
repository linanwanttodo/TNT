import type { FimIdeSettings } from "core/autocomplete/fimSettings";
import { useContext, useEffect, useState } from "react";
import { IdeMessengerContext } from "../../../context/IdeMessenger";
import { useTranslation } from "../../../i18n";

interface FimSettingsBlockProps {
  /** 可选模型 title 列表（autocomplete 角色候选优先，其余模型在后）。 */
  modelTitles: string[];
  /** autocomplete 角色当前所选模型 title，无则 undefined。 */
  selectedAutocompleteTitle?: string;
}

type LoadState =
  | { kind: "loading" }
  | { kind: "ready"; settings: FimIdeSettings }
  | { kind: "unavailable" };

/**
 * 行内补全（FIM）设置块：真实读写宿主设置
 * （enableTabAutocomplete / models.fim / fim.*），
 * 经 fim/getSettings、fim/updateSettings 协议与宿主通信。
 * 宿主不支持时明确显示不可用，不展示假控件。
 */
export function FimSettingsBlock({
  modelTitles,
  selectedAutocompleteTitle,
}: FimSettingsBlockProps) {
  const { t } = useTranslation();
  const ideMessenger = useContext(IdeMessengerContext);
  const [state, setState] = useState<LoadState>({ kind: "loading" });
  const [saveFailed, setSaveFailed] = useState(false);
  // 数值输入的本地文本，失焦/回车时提交；空 = 清除并沿用配置文件。
  const [drafts, setDrafts] = useState<Record<string, string>>({});

  useEffect(() => {
    let cancelled = false;
    ideMessenger
      .request("fim/getSettings", undefined)
      .then((result) => {
        if (cancelled) {
          return;
        }
        if (result.status === "error" || !result.content) {
          setState({ kind: "unavailable" });
          return;
        }
        setState({ kind: "ready", settings: result.content });
      })
      .catch(() => {
        if (!cancelled) {
          setState({ kind: "unavailable" });
        }
      });
    return () => {
      cancelled = true;
    };
  }, [ideMessenger]);

  async function update(patch: Partial<FimIdeSettings>) {
    setSaveFailed(false);
    try {
      const result = await ideMessenger.request("fim/updateSettings", patch);
      if (result.status === "error" || !result.content) {
        setSaveFailed(true);
        return;
      }
      setState({ kind: "ready", settings: result.content });
      setDrafts({});
    } catch {
      setSaveFailed(true);
    }
  }

  if (state.kind === "unavailable") {
    return (
      <>
        <h2 className="agent-settings-heading">{t("fim.title")}</h2>
        <div className="agent-settings-group">
          <div className="agent-settings-row">
            <div className="agent-settings-text">
              <span className="agent-settings-desc">
                {t("fim.unavailable")}
              </span>
            </div>
          </div>
        </div>
      </>
    );
  }

  const settings =
    state.kind === "ready"
      ? state.settings
      : {
          enabled: true,
          modelTitle: "",
          debounceDelayMs: null,
          maxPromptTokens: null,
          prefixPercentage: null,
        };
  const loading = state.kind === "loading";

  const modelMissing =
    settings.modelTitle !== "" && !modelTitles.includes(settings.modelTitle);
  const hasEffectiveModel =
    settings.modelTitle !== ""
      ? !modelMissing
      : Boolean(selectedAutocompleteTitle);

  function numberRow(
    key: "debounceDelayMs" | "maxPromptTokens" | "prefixPercentage",
    label: string,
    desc: string,
    displayValue: number | null,
    toSetting: (value: number) => number,
    inputProps: { min: number; max: number; step: number },
  ) {
    const draft = drafts[key];
    const commit = () => {
      if (draft === undefined) {
        return;
      }
      const trimmed = draft.trim();
      if (trimmed === "") {
        void update({ [key]: null });
        return;
      }
      const parsed = Number(trimmed);
      if (!Number.isFinite(parsed)) {
        setDrafts((prev) => ({ ...prev, [key]: "" }));
        return;
      }
      void update({ [key]: toSetting(parsed) });
    };
    return (
      <div className="agent-settings-row" key={key}>
        <div className="agent-settings-text">
          <span className="agent-settings-title">{label}</span>
          <span className="agent-settings-desc">{desc}</span>
        </div>
        <div className="agent-settings-control">
          <input
            type="number"
            className="agent-settings-number-input"
            aria-label={label}
            disabled={loading}
            min={inputProps.min}
            max={inputProps.max}
            step={inputProps.step}
            placeholder={t("fim.inherit")}
            value={draft ?? (displayValue === null ? "" : String(displayValue))}
            onChange={(event) =>
              setDrafts((prev) => ({ ...prev, [key]: event.target.value }))
            }
            onBlur={commit}
            onKeyDown={(event) => {
              if (event.key === "Enter") {
                event.currentTarget.blur();
              }
            }}
          />
        </div>
      </div>
    );
  }

  return (
    <>
      <h2 className="agent-settings-heading">{t("fim.title")}</h2>
      <div className="agent-settings-group">
        <div className="agent-settings-row">
          <div className="agent-settings-text">
            <span className="agent-settings-title">{t("fim.enable")}</span>
            <span className="agent-settings-desc">{t("fim.enableDesc")}</span>
          </div>
          <div className="agent-settings-control">
            <button
              type="button"
              className="agent-switch"
              data-on={settings.enabled}
              aria-label={t("fim.enable")}
              disabled={loading}
              onClick={() => void update({ enabled: !settings.enabled })}
            />
          </div>
        </div>

        <div className="agent-settings-row">
          <div className="agent-settings-text">
            <span className="agent-settings-title">{t("fim.model")}</span>
            <span className="agent-settings-desc">{t("fim.modelDesc")}</span>
            {!loading && !hasEffectiveModel && (
              <span className="agent-settings-desc" role="alert">
                {modelMissing
                  ? t("fim.modelMissing", { title: settings.modelTitle })
                  : t("fim.noModel")}
              </span>
            )}
          </div>
          <div className="agent-settings-control">
            <select
              className="agent-settings-select"
              aria-label={t("fim.model")}
              disabled={loading}
              value={settings.modelTitle}
              onChange={(event) =>
                void update({ modelTitle: event.target.value })
              }
            >
              <option value="">
                {t("fim.modelFollowRole")}
                {selectedAutocompleteTitle
                  ? `（${selectedAutocompleteTitle}）`
                  : ""}
              </option>
              {modelMissing && (
                <option value={settings.modelTitle}>
                  {t("fim.modelMissing", { title: settings.modelTitle })}
                </option>
              )}
              {modelTitles.map((title) => (
                <option key={title} value={title}>
                  {title}
                </option>
              ))}
            </select>
          </div>
        </div>

        {numberRow(
          "debounceDelayMs",
          t("fim.debounce"),
          t("fim.debounceDesc"),
          settings.debounceDelayMs,
          (value) => value,
          { min: 0, max: 2000, step: 10 },
        )}
        {numberRow(
          "maxPromptTokens",
          t("fim.maxTokens"),
          t("fim.maxTokensDesc"),
          settings.maxPromptTokens,
          (value) => value,
          { min: 128, max: 32768, step: 128 },
        )}
        {numberRow(
          "prefixPercentage",
          t("fim.prefix"),
          t("fim.prefixDesc"),
          settings.prefixPercentage === null
            ? null
            : Math.round(settings.prefixPercentage * 100),
          (value) => value / 100,
          { min: 5, max: 95, step: 5 },
        )}

        {saveFailed && (
          <div className="agent-settings-row">
            <div className="agent-settings-text">
              <span className="agent-settings-desc" role="alert">
                {t("fim.saveFailed")}
              </span>
            </div>
          </div>
        )}
      </div>
    </>
  );
}
