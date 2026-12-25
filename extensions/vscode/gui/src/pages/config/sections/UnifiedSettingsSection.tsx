import { isGuiWritableSettingsKey } from "core/settings/writePolicy";
import { useContext, useMemo, useState } from "react";
import { IdeMessengerContext } from "../../../context/IdeMessenger";
import { useTranslation } from "../../../i18n";
import {
  setSettingsMirror,
  settingsValueAt,
  UI_SETTING_DEFAULTS,
  useSettingsMirror,
  type SettingsSourceView,
} from "../../../util/settingsMirror";
import { SettingsRow } from "../components/SettingsRow";
import { SettingsSelect, SettingsSwitch } from "../components/SettingsControls";

export type SettingsSectionId =
  "models" | "permissions" | "appearance" | "tools" | "advanced";

type FieldType = "toggle" | "select" | "number" | "text" | "list" | "env";

interface FieldDef {
  section: SettingsSectionId;
  key: string;
  label: [string, string]; // [en, zh]
  desc: [string, string];
  type: FieldType;
  options?: { value: string; label: [string, string] }[];
  defaultValue?: unknown;
  min?: number;
  max?: number;
}

const opt = (value: string, en: string, zh: string) => ({
  value,
  label: [en, zh] as [string, string],
});

export const SETTINGS_FIELDS: FieldDef[] = [
  // Permissions
  {
    section: "permissions",
    key: "permissions.defaultMode",
    label: ["Default permission mode", "默认权限模式"],
    desc: ["Mode new sessions start in", "新会话的起始权限模式"],
    type: "select",
    defaultValue: "auto",
    // No bypassPermissions option: the GUI write policy rejects it on
    // every layer, so offering it was a control that always failed
    // (external audit I14). Setting it requires hand-editing the file;
    // a current bypass value is shown as a disabled option below.
    options: [
      opt("auto", "Auto", "Auto"),
      opt("default", "Manual", "Manual"),
      opt("acceptEdits", "Accept edits", "Accept edits"),
      opt("plan", "Plan", "Plan"),
      opt("dontAsk", "Don't ask", "Don't ask"),
    ],
  },
  {
    section: "permissions",
    key: "permissions.allow",
    label: ["Allow rules", "Allow 规则"],
    desc: [
      "One rule per line, e.g. Bash(git status*)",
      "每行一条，如 Bash(git status*)",
    ],
    type: "list",
  },
  {
    section: "permissions",
    key: "permissions.ask",
    label: ["Ask rules", "Ask 规则"],
    desc: ["One rule per line", "每行一条"],
    type: "list",
  },
  {
    section: "permissions",
    key: "permissions.deny",
    label: ["Deny rules", "Deny 规则"],
    desc: ["One rule per line", "每行一条"],
    type: "list",
  },
  {
    section: "permissions",
    key: "permissions.additionalDirectories",
    label: ["Additional directories", "附加目录"],
    desc: ["One path per line", "每行一个路径"],
    type: "list",
  },
  // Appearance & language
  {
    section: "appearance",
    key: "language",
    label: ["Language", "语言"],
    desc: ["UI and response language", "界面与回复语言"],
    type: "select",
    defaultValue: "en",
    options: [opt("zh-CN", "Chinese", "中文"), opt("en", "English", "English")],
  },
  {
    section: "appearance",
    key: "ui.fontSize",
    label: ["Font size", "字号"],
    desc: ["Chat font size in px", "对话字号（px）"],
    type: "number",
    defaultValue: 14,
    min: 10,
    max: 24,
  },
  {
    section: "appearance",
    key: "ui.codeWrap",
    label: ["Wrap code", "代码换行"],
    desc: ["Wrap long code lines", "长代码行自动换行"],
    type: "toggle",
    defaultValue: false,
  },
  {
    section: "appearance",
    key: "ui.submitWithCtrlEnter",
    label: ["Submit with Ctrl+Enter", "Ctrl+Enter 发送"],
    desc: ["Require Ctrl/Cmd+Enter to send", "需要 Ctrl/Cmd+Enter 才发送"],
    type: "toggle",
    defaultValue: UI_SETTING_DEFAULTS.submitWithCtrlEnter,
  },
  {
    section: "appearance",
    key: "ui.usageSummary",
    label: ["Context usage summary", "上下文用量"],
    desc: ["When to show the context ring", "何时显示上下文圆圈"],
    type: "select",
    defaultValue: UI_SETTING_DEFAULTS.usageSummary,
    options: [
      opt("auto", "Auto", "自动"),
      opt("always", "Always", "始终"),
      opt("never", "Never", "从不"),
    ],
  },
  {
    section: "appearance",
    key: "ui.newMessages",
    label: ["New messages while running", "运行中新消息"],
    desc: ["Steer the current turn or queue", "引导当前轮次或排队"],
    type: "select",
    defaultValue: "steer",
    options: [opt("steer", "Steer", "引导"), opt("queue", "Queue", "排队")],
  },
  {
    section: "appearance",
    key: "ui.queuedMessages",
    label: ["Queued messages", "排队消息"],
    desc: ["How queued messages are sent", "排队消息的发送方式"],
    type: "select",
    defaultValue: "steer",
    options: [opt("steer", "Steer", "引导"), opt("queue", "Queue", "排队")],
  },
  {
    section: "appearance",
    key: "ui.showSessionTabs",
    label: ["Session tabs", "会话标签"],
    desc: ["Show agent session tabs", "显示智能体会话标签"],
    type: "toggle",
    defaultValue: true,
  },
  {
    section: "appearance",
    key: "ui.theme",
    label: ["CLI theme", "CLI 主题"],
    desc: [
      "Terminal UI theme; the IDE follows the editor theme",
      "终端主题；IDE 跟随编辑器主题",
    ],
    type: "text",
  },
  // Tools
  {
    section: "tools",
    key: "tools.disabled",
    label: ["Disabled tools", "禁用工具"],
    desc: ["One tool name per line", "每行一个工具名"],
    type: "list",
  },
  {
    section: "tools",
    key: "tools.alwaysAllow",
    label: ["Always-allow tools", "始终允许的工具"],
    desc: ["One tool name per line", "每行一个工具名"],
    type: "list",
  },
  {
    section: "tools",
    key: "codeMode",
    label: ["Code Mode (read-only pilot)", "Code Mode（只读试点）"],
    desc: [
      "Let the agent compose read-only tools in a sandboxed script",
      "允许智能体在沙箱脚本中组合只读工具",
    ],
    type: "toggle",
    defaultValue: false,
  },
  {
    section: "tools",
    key: "commands.disabled",
    label: ["Disabled commands", "禁用命令"],
    desc: ["One command name per line", "每行一个命令名"],
    type: "list",
  },
  {
    section: "tools",
    key: "skills.disabled",
    label: ["Disabled skills", "禁用技能"],
    desc: ["One skill name per line", "每行一个技能名"],
    type: "list",
  },
  // Advanced
  {
    section: "advanced",
    key: "reasoningEffort",
    label: ["Reasoning effort", "推理强度"],
    desc: ["Default thinking effort", "默认思考强度"],
    type: "select",
    options: [
      opt("low", "Low", "低"),
      opt("medium", "Medium", "中"),
      opt("high", "High", "高"),
    ],
  },
  {
    section: "advanced",
    key: "outputStyle",
    label: ["Output style", "输出风格"],
    desc: ["Named output style", "输出风格名称"],
    type: "text",
    defaultValue: "default",
  },
  {
    section: "advanced",
    key: "disableAllHooks",
    label: ["Disable all hooks", "禁用全部 hooks"],
    desc: ["Skip hook execution", "跳过 hooks 执行"],
    type: "toggle",
    defaultValue: false,
  },
  {
    section: "advanced",
    key: "memory.enabled",
    label: ["Memory", "记忆"],
    desc: ["Enable project memory", "启用项目记忆"],
    type: "toggle",
    defaultValue: true,
  },
  {
    section: "advanced",
    key: "team.autoConvoke",
    label: ["Team auto-convoke", "团队自动召集"],
    desc: ["Automatically convene a team", "自动召集团队"],
    type: "toggle",
    defaultValue: false,
  },
  {
    section: "advanced",
    key: "userBrief",
    label: ["Brief mode", "简洁模式"],
    desc: ["Shorter responses by default", "默认更简短的回复"],
    type: "toggle",
    defaultValue: false,
  },
  {
    section: "advanced",
    key: "context.contextWindow",
    label: ["Context window (tokens)", "上下文窗口（tokens）"],
    desc: [
      "Global override for the model context window; a per-model contextLength wins, empty uses model metadata",
      "全局覆盖模型上下文窗口；模型级 contextLength 优先，留空则用模型元数据",
    ],
    type: "number",
    min: 1024,
    max: 10000000,
  },
  {
    section: "advanced",
    key: "autocomplete.enabled",
    label: ["Tab autocomplete", "Tab 补全"],
    desc: ["Inline completion suggestions", "行内补全建议"],
    type: "toggle",
    defaultValue: true,
  },
  {
    section: "advanced",
    key: "autocomplete.timeout",
    label: ["Autocomplete timeout", "补全超时"],
    desc: ["Milliseconds", "毫秒"],
    type: "number",
    defaultValue: 500,
    min: 100,
    max: 5000,
  },
  {
    section: "advanced",
    key: "autocomplete.debounce",
    label: ["Autocomplete debounce", "补全防抖"],
    desc: ["Milliseconds", "毫秒"],
    type: "number",
    defaultValue: 250,
    min: 0,
    max: 2500,
  },
  {
    section: "advanced",
    key: "indexing.enabled",
    label: ["Codebase indexing", "代码库索引"],
    desc: ["Index the workspace for search", "为搜索建立工作区索引"],
    type: "toggle",
    defaultValue: true,
  },
  {
    section: "advanced",
    key: "telemetry.enabled",
    label: ["Telemetry", "遥测"],
    desc: ["Anonymous usage data", "匿名使用数据"],
    type: "toggle",
    defaultValue: true,
  },
  {
    section: "advanced",
    key: "env",
    label: ["Environment", "环境变量"],
    desc: [
      "Values masked; edit in user/local settings.json (project layer forbidden)",
      "值已脱敏；在用户/本地层 settings.json 编辑（项目层禁止）",
    ],
    type: "env",
  },
];

type Layer = "user" | "project" | "local";

function sourceLabel(
  source: SettingsSourceView | undefined,
  zh: boolean,
): string {
  if (!source) return zh ? "默认" : "default";
  const scope = zh
    ? { user: "用户", project: "项目", local: "本地" }[source.scope]
    : source.scope;
  return source.readonly ? `${scope} (.claude)` : scope;
}

function listToText(value: unknown): string {
  return Array.isArray(value) ? value.join("\n") : "";
}

const SECTION_TITLE_KEYS: Partial<Record<SettingsSectionId, string>> = {
  permissions: "settings.nav.permissions",
  appearance: "settings.nav.appearance",
  advanced: "settings.nav.advanced",
};

export function UnifiedSettingsSection({
  section,
}: {
  section: SettingsSectionId;
}) {
  const { t, language } = useTranslation();
  const zh = language === "zh";
  const ideMessenger = useContext(IdeMessengerContext);
  const mirror = useSettingsMirror();
  const [layer, setLayer] = useState<Layer>("user");
  const [query, setQuery] = useState("");
  const [error, setError] = useState<string | undefined>();
  const [drafts, setDrafts] = useState<Record<string, string>>({});

  const fields = useMemo(
    () =>
      SETTINGS_FIELDS.filter(
        (field) =>
          field.section === section &&
          (field.label[0] + field.label[1] + field.key)
            .toLowerCase()
            .includes(query.trim().toLowerCase()),
      ),
    [section, query],
  );

  const update = async (key: string, value: unknown) => {
    setError(undefined);
    const result = await ideMessenger.request("settings/update", {
      key,
      value,
      layer,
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
      // Surface the host reason (e.g. write-policy rejection) instead of
      // a bare "failed" the user cannot act on.
      setError(
        `${zh ? "保存失败" : "Failed to save"}: ${result.error ?? ""}`.trim(),
      );
    }
  };

  const titleKey = SECTION_TITLE_KEYS[section];

  return (
    <div className="agent-settings-page">
      {titleKey && <h1 className="agent-settings-page-title">{t(titleKey)}</h1>}
      <div className="agent-settings-row">
        <div className="agent-settings-text">
          <span className="agent-settings-title">
            {zh ? "写入层" : "Write to"}
          </span>
          <span className="agent-settings-desc">
            {zh
              ? "修改写入所选层；每项右侧标注当前来源层。项目层写入要求项目已信任，且不跟随符号链接"
              : "Changes write to the selected layer; each row shows its source layer. Project-layer writes require a trusted project and never follow symlinks"}
          </span>
        </div>
        <div className="agent-settings-control gap-2">
          <input
            aria-label={zh ? "搜索设置" : "Search settings"}
            placeholder={zh ? "搜索…" : "Search…"}
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            className="agent-settings-input"
          />
          <SettingsSelect
            label={zh ? "写入层" : "Write layer"}
            value={layer}
            onChange={(e) => setLayer(e.target.value as Layer)}
          >
            <option value="user">{zh ? "用户" : "User"}</option>
            <option value="project">{zh ? "项目" : "Project"}</option>
            <option value="local">{zh ? "本地" : "Local"}</option>
          </SettingsSelect>
        </div>
      </div>
      {error && <div role="alert">{error}</div>}
      {mirror.errors.length > 0 && (
        <div role="alert">
          {zh
            ? "设置文件有问题，修复前写入会被拒绝（不会覆盖损坏文件）："
            : "Settings file problem — writes are refused until it is fixed (the malformed file is never overwritten):"}
          {mirror.errors.map((loadError) => (
            <div key={loadError}>{loadError}</div>
          ))}
        </div>
      )}
      <div className="agent-settings-group">
        {fields.map((field) => {
          const raw = settingsValueAt(mirror.settings, field.key);
          const value = raw ?? field.defaultValue;
          const source = mirror.sources[field.key];
          const title = `${field.label[zh ? 1 : 0]} · ${sourceLabel(source, zh)}`;
          const desc = `${field.desc[zh ? 1 : 0]} (${field.key})`;
          if (field.type === "env") {
            // env values are masked host-side and the GUI write policy
            // forbids writing env (never into the project layer, audit
            // #15/#20): show key names only, edit in settings.json
            // user/local layer by hand.
            const envKeys =
              raw && typeof raw === "object"
                ? Object.keys(raw as Record<string, unknown>)
                : [];
            return (
              <SettingsRow key={field.key} title={title} description={desc}>
                <span className="agent-settings-desc">
                  {envKeys.length > 0
                    ? envKeys.map((k) => `${k}=********`).join("  ")
                    : zh
                      ? "未设置（在用户层 settings.json 中编辑，项目层禁止）"
                      : "Not set (edit in user-layer settings.json; project layer is forbidden)"}
                </span>
              </SettingsRow>
            );
          }
          if (!isGuiWritableSettingsKey(field.key, layer)) {
            // Read-only, never a fake control (external audit I14):
            // permission rules, always-allow tools and disableAllHooks
            // are rejected by the GUI write allowlist on every layer,
            // and defaultMode is rejected in the project layer. Show
            // the current value and where to change it instead of an
            // editable control whose save always fails. The writable
            // check is the host's own policy function, so the UI cannot
            // drift from what the host accepts.
            const writableElsewhere = (
              ["user", "project", "local"] as Layer[]
            ).some(
              (candidate) =>
                candidate !== layer &&
                isGuiWritableSettingsKey(field.key, candidate),
            );
            const display =
              field.type === "toggle"
                ? value
                  ? zh
                    ? "开"
                    : "On"
                  : zh
                    ? "关"
                    : "Off"
                : field.type === "list"
                  ? listToText(raw) || (zh ? "未设置" : "Not set")
                  : String(value ?? (zh ? "未设置" : "Not set"));
            return (
              <SettingsRow key={field.key} title={title} description={desc}>
                <span className="agent-settings-desc">
                  {display}
                  {" · "}
                  {writableElsewhere
                    ? zh
                      ? "此层只读，请切换写入层"
                      : "Read-only in this layer; switch the write layer"
                    : zh
                      ? "只读：请直接编辑 settings.json（权限规则也可在工具审批时选择 Always 写入）"
                      : "Read-only: edit settings.json directly (permission rules can also be saved via Always on a tool approval)"}
                </span>
              </SettingsRow>
            );
          }
          if (field.type === "toggle") {
            return (
              <SettingsRow key={field.key} title={title} description={desc}>
                <SettingsSwitch
                  checked={!!value}
                  label={field.label[zh ? 1 : 0]}
                  onChange={(next) => void update(field.key, next)}
                />
              </SettingsRow>
            );
          }
          if (field.type === "select") {
            return (
              <SettingsRow key={field.key} title={title} description={desc}>
                <SettingsSelect
                  label={field.label[zh ? 1 : 0]}
                  value={String(value ?? "")}
                  onChange={(e) => void update(field.key, e.target.value)}
                >
                  {field.options?.map((option) => (
                    <option key={option.value} value={option.value}>
                      {option.label[zh ? 1 : 0]}
                    </option>
                  ))}
                  {field.key === "permissions.defaultMode" &&
                    value === "bypassPermissions" && (
                      <option value="bypassPermissions" disabled>
                        {zh
                          ? "Bypass permissions（已在 settings.json 中设置，界面不可选）"
                          : "Bypass permissions (set in settings.json; not selectable here)"}
                      </option>
                    )}
                </SettingsSelect>
              </SettingsRow>
            );
          }
          if (field.type === "number") {
            return (
              <SettingsRow key={field.key} title={title} description={desc}>
                <input
                  aria-label={field.label[zh ? 1 : 0]}
                  type="number"
                  min={field.min}
                  max={field.max}
                  value={drafts[field.key] ?? String(value ?? "")}
                  onChange={(e) =>
                    setDrafts((d) => ({ ...d, [field.key]: e.target.value }))
                  }
                  onBlur={(e) => {
                    if (e.target.value.trim() === "") {
                      void update(field.key, undefined);
                      return;
                    }
                    const n = Number(e.target.value);
                    if (!Number.isFinite(n)) return;
                    if (field.min !== undefined && n < field.min) return;
                    if (field.max !== undefined && n > field.max) return;
                    void update(field.key, n);
                  }}
                />
              </SettingsRow>
            );
          }
          const text =
            drafts[field.key] ??
            (field.type === "list" ? listToText(raw) : String(value ?? ""));
          return (
            <SettingsRow key={field.key} title={title} description={desc}>
              {field.type === "text" ? (
                <input
                  aria-label={field.label[zh ? 1 : 0]}
                  value={text}
                  onChange={(e) =>
                    setDrafts((d) => ({ ...d, [field.key]: e.target.value }))
                  }
                  onBlur={(e) => void update(field.key, e.target.value)}
                />
              ) : (
                <textarea
                  aria-label={field.label[zh ? 1 : 0]}
                  value={text}
                  rows={3}
                  onChange={(e) =>
                    setDrafts((d) => ({ ...d, [field.key]: e.target.value }))
                  }
                  onBlur={(e) => {
                    void update(
                      field.key,
                      e.target.value
                        .split("\n")
                        .map((line) => line.trim())
                        .filter(Boolean),
                    );
                  }}
                />
              )}
            </SettingsRow>
          );
        })}
      </div>
      {section === "models" && <ModelSecrets zh={zh} />}
    </div>
  );
}

interface ModelEntry {
  name: string;
  provider?: string;
  model?: string;
  apiBase?: string;
  apiKey?: unknown;
  [key: string]: unknown;
}

function apiKeyKind(apiKey: unknown, zh: boolean): string {
  if (apiKey && typeof apiKey === "object") {
    const ref = apiKey as Record<string, unknown>;
    if (typeof ref.$secret === "string")
      return `$secret: ${ref.$secret} (${zh ? "已设置" : "set"})`;
    if (typeof ref.$env === "string") return `$env: ${ref.$env}`;
    if (ref.$plaintext === true)
      return zh ? "明文（建议迁入 secret）" : "plaintext (move to secret)";
  }
  if (typeof apiKey === "string" && apiKey)
    return zh ? "明文（建议迁入 secret）" : "plaintext (move to secret)";
  return zh ? "未设置" : "not set";
}

/** $secret entry UI: writes via the host into the shared secret store, never echoes values. */
function ModelSecrets({ zh }: { zh: boolean }) {
  const ideMessenger = useContext(IdeMessengerContext);
  const mirror = useSettingsMirror();
  const models = (
    Array.isArray(mirror.settings.models) ? mirror.settings.models : []
  ) as ModelEntry[];
  const [values, setValues] = useState<Record<string, string>>({});
  const [status, setStatus] = useState<Record<string, string>>({});

  const save = async (model: ModelEntry) => {
    const value = values[model.name];
    if (!value) return;
    setStatus((s) => ({ ...s, [model.name]: zh ? "保存中…" : "Saving…" }));
    // One host-side operation (audit #20): the host validates the target
    // model/layer, stores the secret under a model-level name, then
    // points only this model's apiKey at it. No merged-view write-back,
    // other models' plaintext keys are untouched, and a failure is
    // reported here instead of silently half-saving.
    const result = await ideMessenger.request("settings/saveModelSecret", {
      modelName: model.name,
      value,
    });
    if (result.status === "success") {
      setValues((v) => ({ ...v, [model.name]: "" }));
      setSettingsMirror(
        result.content.settings,
        ["models"],
        result.content.sources,
        result.content.layers,
        result.content.errors ?? [],
      );
      setStatus((s) => ({
        ...s,
        [model.name]: zh ? "已存入 secret" : "Stored in secret storage",
      }));
    } else {
      setStatus((s) => ({
        ...s,
        [model.name]:
          `${zh ? "保存失败" : "Failed to save"}: ${result.error ?? ""}`.trim(),
      }));
    }
  };

  if (models.length === 0) return null;
  return (
    <>
      <h2 className="agent-settings-heading">
        {zh ? "模型密钥（$secret）" : "Model secrets ($secret)"}
      </h2>
      <div className="agent-settings-group">
        {models.map((model) => (
          <SettingsRow
            key={model.name}
            title={model.name}
            description={`${model.provider ?? ""} ${model.model ?? ""} · ${apiKeyKind(model.apiKey, zh)}`}
          >
            <input
              aria-label={`${model.name} API key`}
              type="password"
              autoComplete="off"
              placeholder={zh ? "输入新密钥" : "New API key"}
              value={values[model.name] ?? ""}
              onChange={(e) =>
                setValues((v) => ({ ...v, [model.name]: e.target.value }))
              }
            />
            <button type="button" onClick={() => void save(model)}>
              {zh ? "保存" : "Save"}
            </button>
            {status[model.name] && <span>{status[model.name]}</span>}
          </SettingsRow>
        ))}
      </div>
    </>
  );
}
