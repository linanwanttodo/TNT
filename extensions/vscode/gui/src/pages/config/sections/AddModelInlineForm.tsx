import { useContext, useMemo, useState } from "react";
import { IdeMessengerContext } from "../../../context/IdeMessenger";
import { useTranslation } from "../../../i18n";
import { setSettingsMirror } from "../../../util/settingsMirror";
import { providers } from "../../AddNewModel/configs/providers";
import { SettingsRow } from "../components/SettingsRow";

const ROLE_OPTIONS = [
  "chat",
  "edit",
  "apply",
  "summarize",
  "autocomplete",
  "embed",
  "rerank",
] as const;

/**
 * Inline add-model form for the settings page (replaces the legacy
 * translucent dialog in this surface; the dialog form remains only for
 * onboarding). Saves through the host-validated `settings/addModel`
 * channel: the model lands in the user layer of unified settings and
 * the API key goes to secret storage as a model-level `$secret`
 * reference — it is never echoed back or written to settings.json.
 *
 * Scope: the CLI merges settings models into its runtime model
 * table, so a saved model is selectable there; a $secret key stays
 * in this editor's secret storage, which the CLI cannot read, and
 * the IDE model picker still comes from config. The form says so.
 */
export function AddModelInlineForm({
  existingNames,
  onDone,
  onCancel,
}: {
  existingNames: string[];
  onDone: (modelName: string) => void;
  onCancel: () => void;
}) {
  const { language } = useTranslation();
  const zh = language === "zh";
  const ideMessenger = useContext(IdeMessengerContext);

  const providerOptions = useMemo(() => {
    const byId = new Map<string, (typeof providers)[string]>();
    for (const provider of Object.values(providers)) {
      if (provider && !byId.has(provider.provider)) {
        byId.set(provider.provider, provider);
      }
    }
    return [...byId.values()]
      .map((provider) => provider!)
      .sort((a, b) => a.title.localeCompare(b.title));
  }, []);

  const [provider, setProvider] = useState(
    providers["openai"]?.provider ?? providerOptions[0]?.provider ?? "",
  );
  const [name, setName] = useState("");
  const [model, setModel] = useState("");
  const [apiKey, setApiKey] = useState("");
  const [apiBase, setApiBase] = useState("");
  const [contextLength, setContextLength] = useState("");
  const [roles, setRoles] = useState<string[]>([
    "chat",
    "edit",
    "apply",
    "summarize",
  ]);
  const [error, setError] = useState<string | undefined>();
  const [saving, setSaving] = useState(false);

  const validate = (): string | undefined => {
    if (!provider.trim()) return zh ? "请选择供应商" : "Provider is required";
    if (!name.trim()) return zh ? "请填写模型名称" : "Model name is required";
    if (existingNames.includes(name.trim())) {
      return zh
        ? `已存在同名模型「${name.trim()}」，请换一个名称`
        : `A model named "${name.trim()}" already exists`;
    }
    if (!model.trim()) return zh ? "请填写模型 ID" : "Model ID is required";
    if (apiBase.trim()) {
      try {
        const url = new URL(apiBase.trim());
        if (url.protocol !== "http:" && url.protocol !== "https:") {
          throw new Error("protocol");
        }
      } catch {
        return zh
          ? "API Base 必须是 http(s) URL"
          : "API base must be an http(s) URL";
      }
    }
    if (contextLength.trim()) {
      const value = Number(contextLength);
      if (!Number.isInteger(value) || value <= 0) {
        return zh
          ? "上下文长度必须是正整数"
          : "Context length must be a positive integer";
      }
    }
    return undefined;
  };

  const save = async () => {
    const validationError = validate();
    if (validationError) {
      setError(validationError);
      return;
    }
    setError(undefined);
    setSaving(true);
    const result = await ideMessenger.request("settings/addModel", {
      model: {
        name: name.trim(),
        provider: provider.trim(),
        model: model.trim(),
        ...(apiBase.trim() ? { apiBase: apiBase.trim() } : {}),
        ...(contextLength.trim()
          ? { contextLength: Number(contextLength) }
          : {}),
        ...(roles.length > 0 ? { roles } : {}),
      },
      ...(apiKey ? { apiKey } : {}),
    });
    setSaving(false);
    if (result.status === "success") {
      setApiKey("");
      setSettingsMirror(
        result.content.settings,
        ["models"],
        result.content.sources,
        result.content.layers,
        result.content.errors ?? [],
      );
      onDone(result.content.modelName);
    } else {
      setError(
        `${zh ? "添加失败" : "Failed to add model"}: ${result.error ?? ""}`.trim(),
      );
    }
  };

  const toggleRole = (role: string) =>
    setRoles((current) =>
      current.includes(role)
        ? current.filter((entry) => entry !== role)
        : [...current, role],
    );

  return (
    <div className="agent-add-model-form">
      <h2 className="agent-settings-heading">
        {zh ? "添加模型" : "Add model"}
      </h2>
      <p className="agent-settings-subtitle">
        {zh
          ? "模型保存在 settings.json，CLI 可直接选用；但密钥存入编辑器 secret 存储，CLI 无法读取（CLI 使用请改用 $env 引用），IDE 模型选择器仍来自 config。"
          : "The model is saved to settings.json and is selectable in the CLI. Note: the API key goes to this editor's secret storage, which the CLI cannot read (use a $env reference for CLI use), and the IDE model picker still comes from config."}
      </p>
      <div className="agent-settings-group">
        <SettingsRow
          title={zh ? "供应商" : "Provider"}
          description={zh ? "模型服务商" : "Model provider"}
        >
          <select
            aria-label={zh ? "供应商" : "Provider"}
            value={provider}
            onChange={(e) => setProvider(e.target.value)}
          >
            {providerOptions.map((option) => (
              <option key={option.provider} value={option.provider}>
                {option.title}
              </option>
            ))}
          </select>
        </SettingsRow>
        <SettingsRow
          title={zh ? "模型名称" : "Model name"}
          description={zh ? "列表中显示的名称，需唯一" : "Unique display name"}
        >
          <input
            aria-label={zh ? "模型名称" : "Model name"}
            value={name}
            onChange={(e) => setName(e.target.value)}
            placeholder={zh ? "如 deepseek-flash" : "e.g. deepseek-flash"}
          />
        </SettingsRow>
        <SettingsRow
          title={zh ? "模型 ID" : "Model ID"}
          description={zh ? "供应商侧的模型标识" : "Provider-side model id"}
        >
          <input
            aria-label={zh ? "模型 ID" : "Model ID"}
            value={model}
            onChange={(e) => setModel(e.target.value)}
            placeholder={zh ? "如 deepseek-chat" : "e.g. deepseek-chat"}
          />
        </SettingsRow>
        <SettingsRow
          title="API Key"
          description={
            zh
              ? "存入系统密钥存储（$secret），不回显、不写 settings.json"
              : "Stored in secret storage ($secret); never echoed or written to settings.json"
          }
        >
          <input
            aria-label="API Key"
            type="password"
            autoComplete="off"
            value={apiKey}
            onChange={(e) => setApiKey(e.target.value)}
            placeholder={zh ? "输入 API Key（可空）" : "API key (optional)"}
          />
        </SettingsRow>
        <SettingsRow
          title="API Base"
          description={zh ? "可选，自定义端点" : "Optional custom endpoint"}
        >
          <input
            aria-label="API Base"
            value={apiBase}
            onChange={(e) => setApiBase(e.target.value)}
            placeholder="https://api.example.com/v1"
          />
        </SettingsRow>
        <SettingsRow
          title={zh ? "上下文长度" : "Context length"}
          description={zh ? "可选，token 数" : "Optional, in tokens"}
        >
          <input
            aria-label={zh ? "上下文长度" : "Context length"}
            type="number"
            min={1}
            value={contextLength}
            onChange={(e) => setContextLength(e.target.value)}
            placeholder="128000"
          />
        </SettingsRow>
        <SettingsRow
          title={zh ? "角色" : "Roles"}
          description={zh ? "该模型可承担的角色" : "Roles this model can serve"}
        >
          <div className="agent-add-model-roles">
            {ROLE_OPTIONS.map((role) => (
              <label key={role} className="agent-add-model-role">
                <input
                  type="checkbox"
                  aria-label={role}
                  checked={roles.includes(role)}
                  onChange={() => toggleRole(role)}
                />
                {role}
              </label>
            ))}
          </div>
        </SettingsRow>
      </div>
      {error && (
        <div role="alert" className="agent-add-model-error">
          {error}
        </div>
      )}
      <div className="agent-add-model-actions">
        <button
          type="button"
          className="agent-add-model-cancel"
          onClick={onCancel}
          disabled={saving}
        >
          {zh ? "取消" : "Cancel"}
        </button>
        <button
          type="button"
          className="agent-add-model-save"
          onClick={() => void save()}
          disabled={saving}
        >
          {saving
            ? zh
              ? "保存中…"
              : "Saving…"
            : zh
              ? "添加模型"
              : "Add model"}
        </button>
      </div>
    </div>
  );
}
