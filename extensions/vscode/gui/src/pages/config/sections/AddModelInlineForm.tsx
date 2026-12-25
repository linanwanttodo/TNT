import { PlusIcon } from "@heroicons/react/24/outline";
import {
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
  type MouseEvent as ReactMouseEvent,
} from "react";
import { createPortal } from "react-dom";
import { IdeMessengerContext } from "../../../context/IdeMessenger";
import { useTranslation } from "../../../i18n";
import { setSettingsMirror } from "../../../util/settingsMirror";
import { providers } from "../../AddNewModel/configs/providers";
import { SettingsField, SettingsSelect } from "../components/SettingsControls";

const ROLE_OPTIONS = [
  "chat",
  "edit",
  "apply",
  "summarize",
  "autocomplete",
  "embed",
  "rerank",
  "advisor",
] as const;

/**
 * Drawer for adding a model from the settings page. Saves through the
 * host-validated `settings/addModel` channel: the model lands in the
 * user layer of unified settings and the API key goes to the shared
 * secret store as a model-level `$secret` reference — it is never
 * echoed back or written to settings.json.
 *
 * Scope: settings models merge into the runtime model table on both
 * surfaces, so a saved model is selectable in the IDE picker and the
 * CLI, and its $secret key resolves from the shared secret store in
 * both. The form says so.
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
  const dialogRef = useRef<HTMLDivElement>(null);
  const nameInputRef = useRef<HTMLInputElement>(null);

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

  useEffect(() => {
    const previous =
      document.activeElement instanceof HTMLElement
        ? document.activeElement
        : null;
    nameInputRef.current?.focus();
    return () => {
      previous?.focus();
    };
  }, []);

  useEffect(() => {
    const handleKeyDown = (event: KeyboardEvent) => {
      // A drawer is a layer, not a modal: keys meant for another dialog on
      // the page must not be swallowed.
      if (
        dialogRef.current &&
        event.target instanceof Node &&
        !dialogRef.current.contains(event.target)
      ) {
        return;
      }
      if (event.key === "Escape" && !saving) {
        event.preventDefault();
        onCancel();
        return;
      }
      if (event.key !== "Tab" || !dialogRef.current) return;
      const focusable = dialogRef.current.querySelectorAll<HTMLElement>(
        'button:not([disabled]), select:not([disabled]), input:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])',
      );
      if (focusable.length === 0) return;
      const first = focusable[0];
      const last = focusable[focusable.length - 1];
      if (event.shiftKey && document.activeElement === first) {
        event.preventDefault();
        last.focus();
      } else if (!event.shiftKey && document.activeElement === last) {
        event.preventDefault();
        first.focus();
      }
    };
    document.addEventListener("keydown", handleKeyDown);
    return () => document.removeEventListener("keydown", handleKeyDown);
  }, [saving, onCancel]);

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

  const onBackdropMouseDown = (event: ReactMouseEvent) => {
    if (event.target === event.currentTarget && !saving) {
      onCancel();
    }
  };

  const content = (
    <div
      className="agent-modal-backdrop"
      role="presentation"
      onMouseDown={onBackdropMouseDown}
    >
      <div
        ref={dialogRef}
        className="agent-model-drawer"
        role="dialog"
        aria-modal="true"
        aria-labelledby="add-model-title"
      >
        <div className="agent-drawer-header">
          <div>
            <h2 id="add-model-title" className="agent-drawer-title">
              {zh ? "添加模型" : "Add model"}
            </h2>
            <p className="agent-drawer-subtitle">
              {zh
                ? "模型保存在 settings.json，IDE 模型选择器与 CLI 均可直接选用；密钥存入共享密钥库（$secret），不回显、不写入 settings.json。"
                : "The model is saved to settings.json and is selectable in the IDE picker and the CLI. The API key goes to the shared secret store ($secret); it is never echoed or written to settings.json."}
            </p>
          </div>
          <button
            type="button"
            className="agent-drawer-close"
            aria-label={zh ? "关闭" : "Close"}
            disabled={saving}
            onClick={onCancel}
          >
            <svg
              viewBox="0 0 16 16"
              width="14"
              height="14"
              aria-hidden="true"
              fill="none"
              stroke="currentColor"
              strokeWidth="1.5"
            >
              <path d="M4 4l8 8M12 4l-8 8" />
            </svg>
          </button>
        </div>

        <div className="agent-drawer-scroll">
          <section className="agent-drawer-section">
            <h3 className="agent-drawer-section-title">
              {zh ? "模型" : "Model"}
            </h3>
            <SettingsField
              label={zh ? "供应商" : "Provider"}
              htmlFor="add-model-provider"
              required
            >
              <SettingsSelect
                id="add-model-provider"
                label={zh ? "供应商" : "Provider"}
                value={provider}
                onChange={(e) => setProvider(e.target.value)}
                className="agent-field-select"
              >
                {providerOptions.map((option) => (
                  <option key={option.provider} value={option.provider}>
                    {option.title}
                  </option>
                ))}
              </SettingsSelect>
            </SettingsField>
            <SettingsField
              label={zh ? "模型名称" : "Model name"}
              htmlFor="add-model-name"
              hint={zh ? "列表中显示的名称，需唯一" : "Unique display name"}
              required
            >
              <input
                ref={nameInputRef}
                id="add-model-name"
                aria-label={zh ? "模型名称" : "Model name"}
                value={name}
                onChange={(e) => setName(e.target.value)}
                placeholder={zh ? "如 deepseek-flash" : "e.g. deepseek-flash"}
              />
            </SettingsField>
            <SettingsField
              label={zh ? "模型 ID" : "Model ID"}
              htmlFor="add-model-model-id"
              hint={zh ? "供应商侧的模型标识" : "Provider-side model id"}
              required
            >
              <input
                id="add-model-model-id"
                aria-label={zh ? "模型 ID" : "Model ID"}
                value={model}
                onChange={(e) => setModel(e.target.value)}
                placeholder={zh ? "如 deepseek-chat" : "e.g. deepseek-chat"}
              />
            </SettingsField>
          </section>

          <section className="agent-drawer-section">
            <h3 className="agent-drawer-section-title">
              {zh ? "连接" : "Connection"}
            </h3>
            <SettingsField
              label="API Key"
              htmlFor="add-model-api-key"
              hint={
                zh
                  ? "存入共享密钥库（$secret），不回显、不写 settings.json"
                  : "Stored in the shared secret store ($secret); never echoed or written to settings.json"
              }
            >
              <input
                id="add-model-api-key"
                aria-label="API Key"
                type="password"
                autoComplete="off"
                value={apiKey}
                onChange={(e) => setApiKey(e.target.value)}
                placeholder={zh ? "输入 API Key（可空）" : "API key (optional)"}
              />
            </SettingsField>
            <div className="agent-field-row">
              <SettingsField
                label="API Base"
                htmlFor="add-model-api-base"
                hint={zh ? "可选，自定义端点" : "Optional custom endpoint"}
              >
                <input
                  id="add-model-api-base"
                  aria-label="API Base"
                  value={apiBase}
                  onChange={(e) => setApiBase(e.target.value)}
                  placeholder="https://api.example.com/v1"
                />
              </SettingsField>
              <SettingsField
                label={zh ? "上下文长度" : "Context length"}
                htmlFor="add-model-context"
                hint={zh ? "可选，token 数" : "Optional, in tokens"}
              >
                <input
                  id="add-model-context"
                  aria-label={zh ? "上下文长度" : "Context length"}
                  type="number"
                  min={1}
                  value={contextLength}
                  onChange={(e) => setContextLength(e.target.value)}
                  placeholder="128000"
                />
              </SettingsField>
            </div>
          </section>

          <section className="agent-drawer-section">
            <h3 className="agent-drawer-section-title">
              {zh ? "角色" : "Roles"}
            </h3>
            <p className="agent-drawer-section-desc">
              {zh ? "该模型可承担的角色" : "Roles this model can serve"}
            </p>
            <div className="agent-role-grid">
              {ROLE_OPTIONS.map((role) => {
                const active = roles.includes(role);
                return (
                  <button
                    key={role}
                    type="button"
                    role="switch"
                    aria-checked={active}
                    aria-label={role}
                    className="agent-role-chip"
                    data-on={active}
                    onClick={() => toggleRole(role)}
                  >
                    {role}
                  </button>
                );
              })}
            </div>
          </section>

          {error && (
            <div role="alert" className="agent-add-model-error">
              {error}
            </div>
          )}
        </div>

        <div className="agent-drawer-footer">
          <button
            type="button"
            className="agent-drawer-btn"
            onClick={onCancel}
            disabled={saving}
          >
            {zh ? "取消" : "Cancel"}
          </button>
          <button
            type="button"
            className="agent-drawer-btn agent-drawer-btn-primary"
            onClick={() => void save()}
            disabled={saving}
          >
            <PlusIcon className="h-3.5 w-3.5" aria-hidden="true" />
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
    </div>
  );

  return createPortal(content, document.body);
}
