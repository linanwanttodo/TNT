import React from "react";
import ReactDOM from "react-dom/client";
import { Provider, useSelector } from "react-redux";
import { MemoryRouter } from "react-router-dom";
import "./styles/theme-tokens.css";
import "./styles/agent-pane.css";
import "./index.css";
import AgentWindowShell from "./components/AgentWindow/AgentWindowShell";
import { Chat } from "./pages/gui/Chat";
import ConfigPage from "./pages/config";
import Automation from "./pages/automation";
import HistoryPage from "./pages/history";
import MeetingPage from "./pages/meeting";
import Stats from "./pages/stats";
import { AuthProvider } from "./context/Auth";
import { IdeMessengerProvider } from "./context/IdeMessenger";
import {
  executeMockSystemCommand,
  MOCK_SYSTEM_COMMANDS,
  MockIdeMessenger,
} from "./context/MockIdeMessenger";
import { MainEditorProvider } from "./components/mainInput/TipTapEditor";
import TextDialog from "./components/dialogs";
import { setupStore } from "./redux/store";
import { configSlice, EMPTY_CONFIG } from "./redux/slices/configSlice";
import { sessionSlice } from "./redux/slices/sessionSlice";
import { setShowDialog } from "./redux/slices/uiSlice";
import {
  setWorkflowPanelOpen,
  workflowEventReceived,
  workflowListReceived,
} from "./redux/slices/workflowSlice";
import { ENGINE_BUILTIN_TOOLS } from "./util/builtinTools";
import {
  AGENT_ROLES,
  AgentAvatar,
  WorkflowIcon,
} from "./components/icons/AgentAvatar";
import { KernelIcon } from "./components/icons/kernelIcons";
import {
  MOCK_ACP_KERNELS,
  mockAcpConfigOptions,
} from "./context/MockIdeMessenger";
import { setSettingsMirror } from "./util/settingsMirror";

const model = {
  model: "deepseek-flash",
  provider: "deepseek",
  underlyingProviderName: "deepseek",
  title: "deepseek-flash",
  // As serialized for a settings-sourced model: no key in the webview,
  // hasApiKey carries the picker's enabled state.
  apiKey: "",
  hasApiKey: true,
  sourceFile: "settings.json",
  apiBase: "https://api.deepseek.com",
  contextLength: 500000,
  configurationStatus: "valid",
  roles: ["chat", "edit", "apply", "summarize"],
};

const secondModel = {
  model: "gpt-4o-mini",
  provider: "openai",
  underlyingProviderName: "openai",
  title: "gpt-4o-mini",
  apiKey: "sk-preview",
  apiBase: "https://api.openai.com/v1",
  contextLength: 128000,
  configurationStatus: "valid",
  roles: ["chat", "edit", "apply", "summarize"],
};

const fimModel = {
  model: "qwen2.5-coder-1.5b",
  provider: "ollama",
  underlyingProviderName: "ollama",
  title: "qwen2.5-coder-1.5b",
  apiBase: "http://localhost:11434",
  contextLength: 32768,
  configurationStatus: "valid",
  roles: ["autocomplete"],
};

class PreviewIdeMessenger extends MockIdeMessenger {
  override post<T extends keyof any>(messageType: T, data: any): void {
    const handler = (this.responseHandlers as any)[messageType as string];
    if (handler) {
      void Promise.resolve(handler(data)).catch((error) =>
        console.error("Preview handler failed", messageType, error),
      );
    }
  }
}

const mock = new PreviewIdeMessenger();

// Preview-only meeting sample so the panel can be screenshotted without a
// host. The product page talks to the extension-host meeting service.
const previewMeetingState = {
  snapshot: {
    topic: "缓存层是否值得重构",
    phase: "idle",
    round: 1,
    members: [
      {
        id: "architect",
        name: "architect",
        role: "architect",
        status: "reported",
        kind: "native",
        branch: "tnt-meeting/preview/architect",
        roundsSpoken: 1,
      },
      {
        id: "ext-agent",
        name: "ext-agent",
        role: "external",
        status: "working",
        kind: "acp",
        kernelId: "ext-agent",
        kernelName: "External Agent",
        branch: "tnt-meeting/preview/ext-agent",
        roundsSpoken: 0,
      },
    ],
    messages: [
      {
        id: "m1",
        round: 1,
        phase: "broadcast",
        authorId: "host",
        body: "缓存层是否值得重构",
        mentions: [],
        ts: Date.now() - 60000,
      },
      {
        id: "m2",
        round: 1,
        phase: "report",
        authorId: "architect",
        body: "结论：先做失效策略收敛，不必整体重构。\nFINDING: 失效路径有三处重复实现\nTODO: 合并失效入口并补回归测试",
        mentions: [],
        ts: Date.now() - 30000,
      },
    ],
    board: {
      goal: "缓存层是否值得重构",
      findings: ["失效路径有三处重复实现"],
      decisions: [],
      todos: ["合并失效入口并补回归测试"],
    },
    budget: { maxRounds: 6, spentUsd: 0.012, spentTokens: 4200 },
  },
  pendingPermissions: [
    {
      id: "perm-preview",
      memberId: "ext-agent",
      title: "External member External Agent asks permission",
      detail: "Write notes.txt",
      options: [
        { id: "allow-once", label: "Allow once", kind: "allow_once" },
        { id: "reject-once", label: "Reject", kind: "reject_once" },
      ],
    },
  ],
  kernels: [
    {
      id: "ext-agent",
      name: "External Agent",
      command: "ext-agent",
      args: [],
      installed: true,
    },
  ],
  kernelErrors: [],
  running: true,
};
(mock.responseHandlers as any)["meeting/getState"] = async () =>
  previewMeetingState;
(mock.responseHandlers as any)["meeting/processLog"] = async () => ({
  processLog: "[tool] grep cache invalidation paths\n[fs] wrote notes.txt",
});

const store = setupStore({ ideMessenger: mock });

function configState() {
  return store.getState().config.config;
}

function setConfig(next: any) {
  store.dispatch(configSlice.actions.updateConfig(next));
}

store.dispatch(
  configSlice.actions.setConfigResult({
    config: {
      ...EMPTY_CONFIG,
      tools: ENGINE_BUILTIN_TOOLS,
      modelsByRole: {
        ...EMPTY_CONFIG.modelsByRole,
        chat: [model as any, secondModel as any],
        edit: [model as any, secondModel as any],
        apply: [model as any, secondModel as any],
        summarize: [model as any, secondModel as any],
        commitMessage: [model as any, secondModel as any],
        autocomplete: [fimModel as any],
      },
      selectedModelByRole: {
        ...EMPTY_CONFIG.selectedModelByRole,
        chat: model as any,
        edit: model as any,
        apply: model as any,
        summarize: model as any,
        autocomplete: fimModel as any,
      },
    },
    errors: [],
    configLoadInterrupted: false,
  }),
);

// Make the preview interactive: model add/delete/select and shared settings
// update the in-memory store instead of being dropped by the mock messenger.

// ── Agent-window preview data (mock, in-memory only) ────────────────────
// Stateful so pin/archive/fork/delete/stage/revert visibly work in the
// browser preview. This is preview scaffolding, not product data.
const previewSessions: any[] = [
  {
    sessionId: "preview-session",
    title: "帮我看一下这个项目，全面分析",
    dateCreated: new Date().toISOString(),
    workspaceDirectory: "/home/user/project",
    pinned: true,
  },
  {
    sessionId: "preview-1",
    title: "Refactor auth middleware",
    dateCreated: new Date(Date.now() - 3600000).toISOString(),
    workspaceDirectory: "/home/user/project",
  },
  {
    sessionId: "preview-2",
    title: "Fix flaky workflow test",
    dateCreated: new Date(Date.now() - 86400000).toISOString(),
    workspaceDirectory: "/home/user/project",
    unread: true,
  },
  {
    sessionId: "preview-3",
    title: "Old experiment",
    dateCreated: new Date(Date.now() - 9 * 86400000).toISOString(),
    workspaceDirectory: "/home/user/other-repo",
    archived: true,
  },
  {
    sessionId: "preview-4",
    title: "Docs sweep",
    dateCreated: new Date(Date.now() - 2 * 86400000).toISOString(),
    workspaceDirectory: "/home/user/other-repo",
  },
];
const previewGit: any = {
  root: "/home/user/project",
  branch: "lotus/agent-window-v2",
  branches: ["lotus/agent-window-v2", "main"],
  files: [
    {
      path: "extensions/vscode/gui/src/pages/gui/Chat.tsx",
      indexStatus: " ",
      worktreeStatus: "M",
      stagedAdditions: 0,
      stagedDeletions: 0,
      unstagedAdditions: 6,
      unstagedDeletions: 3,
      binary: false,
    },
    {
      path: "extensions/vscode/gui/src/styles/agent-pane.css",
      indexStatus: "M",
      worktreeStatus: " ",
      stagedAdditions: 2,
      stagedDeletions: 1,
      unstagedAdditions: 0,
      unstagedDeletions: 0,
      binary: false,
    },
    {
      path: "notes/todo.md",
      indexStatus: "?",
      worktreeStatus: "?",
      stagedAdditions: 0,
      stagedDeletions: 0,
      unstagedAdditions: 12,
      unstagedDeletions: 0,
      binary: false,
    },
  ],
};

let previewFimSettings = {
  enabled: true,
  modelTitle: "qwen2.5-coder-1.5b",
  debounceDelayMs: 200 as number | null,
  maxPromptTokens: 2048 as number | null,
  prefixPercentage: 0.3 as number | null,
};

mock.responseHandlers = {
  ...mock.responseHandlers,
  "fim/getSettings": async () => ({ ...previewFimSettings }) as any,
  "fim/updateSettings": async (patch: any) => {
    previewFimSettings = { ...previewFimSettings, ...patch };
    return { ...previewFimSettings } as any;
  },
  "config/getSerializedProfileInfo": async () =>
    ({
      profileId: "local",
      profiles: [
        {
          id: "local",
          title: "Local",
          iconUrl: "",
          uri: "",
          fullSlug: {
            ownerSlug: "local",
            packageSlug: "local",
            versionSlug: "local",
          },
        },
      ],
      result: {
        config: configState(),
        errors: [],
        configLoadInterrupted: false,
      },
    }) as any,
  "config/addModel": async ({ model: newModel }: any) => {
    const current = configState();
    const roles = ["chat", "edit", "apply", "summarize"] as const;
    const added = {
      ...newModel,
      provider: newModel.provider,
      title: newModel.title,
      model: newModel.model,
      underlyingProviderName: newModel.provider,
      configurationStatus: "valid",
      roles: [...roles],
    };
    const modelsByRole = { ...current.modelsByRole };
    for (const role of roles) {
      const list = modelsByRole[role] ?? [];
      if (!list.some((m) => m.title === added.title)) {
        modelsByRole[role] = [...list, added as any];
      }
    }
    setConfig({
      ...current,
      modelsByRole,
      selectedModelByRole: {
        ...current.selectedModelByRole,
        chat: current.selectedModelByRole.chat ?? (added as any),
      },
    });
    return undefined as any;
  },
  "config/deleteModel": async ({ title }: any) => {
    const current = configState();
    const roles = [
      "chat",
      "edit",
      "apply",
      "summarize",
      "autocomplete",
    ] as const;
    const modelsByRole = { ...current.modelsByRole };
    const selectedModelByRole = { ...current.selectedModelByRole };
    for (const role of roles) {
      const list = (modelsByRole[role] ?? []).filter((m) => m.title !== title);
      modelsByRole[role] = list;
      if (selectedModelByRole[role]?.title === title) {
        selectedModelByRole[role] = list[0] ?? null;
      }
    }
    setConfig({ ...current, modelsByRole, selectedModelByRole });
    return undefined as any;
  },
  "config/updateSelectedModel": async ({ role, title }: any) => {
    const current = configState();
    const roles = [
      "chat",
      "edit",
      "apply",
      "summarize",
      "autocomplete",
      "embed",
      "rerank",
      "subagent",
      "search",
      "commitMessage",
      "advisor",
    ] as const;
    let match = null;
    for (const r of roles) {
      match = (
        current.modelsByRole[r as keyof typeof current.modelsByRole] ?? []
      ).find((m) => m.title === title);
      if (match) break;
    }
    if (match) {
      setConfig({
        ...current,
        selectedModelByRole: {
          ...current.selectedModelByRole,
          [role]: match,
        },
      });
    }
    return undefined as any;
  },
  "config/updateSharedConfig": async (patch: any) => {
    const current = configState();
    setConfig({
      ...current,
      ui: { ...(current.ui ?? {}), ...patch },
    });
    return patch as any;
  },
  "config/openProfile": async () => undefined as any,
  "config/refreshProfiles": async () => undefined as any,
  // plugins/list + plugins/manage + mcp/manage come from the stateful
  // MockIdeMessenger fixtures so the management UI works in preview.
  "settings/get": async () => previewSettingsPayload() as any,
  "settings/update": async ({ key, value }: any) => {
    const parts = String(key).split(".");
    let cursor: any = previewSettings;
    for (const part of parts.slice(0, -1)) cursor = cursor[part] ??= {};
    cursor[parts[parts.length - 1]] = value;
    return previewSettingsPayload() as any;
  },
  "settings/setSecret": async () => ({ stored: true }) as any,
  "settings/saveModelSecret": async ({ modelName }: any) => {
    const secretName = `model:${encodeURIComponent(modelName)}`;
    previewSettings.models = (previewSettings.models ?? []).map((m: any) =>
      m.name === modelName ? { ...m, apiKey: { $secret: secretName } } : m,
    );
    return { ...previewSettingsPayload(), secretName } as any;
  },
  "settings/addModel": async ({ model, apiKey }: any) => {
    const secretName = `model:${encodeURIComponent(model.name)}`;
    previewSettings.models = [
      ...(previewSettings.models ?? []),
      { ...model, ...(apiKey ? { apiKey: { $secret: secretName } } : {}) },
    ];
    return {
      ...previewSettingsPayload(),
      modelName: model.name,
      ...(apiKey ? { secretName } : {}),
    } as any;
  },
  "settings/deleteModel": async ({ modelName }: any) => {
    previewSettings.models = (previewSettings.models ?? []).filter(
      (m: any) => m.name !== modelName,
    );
    return { ...previewSettingsPayload(), modelName } as any;
  },
  "settings/openEditor": async () => undefined as any,
  "settings/reportLocalStorage": async () =>
    ({ applied: [], ignored: [] }) as any,
  // System slash commands, mirroring the host's command set so the
  // preview dropdown and send path behave like the real pane.
  "commands/list": async () => ({ commands: MOCK_SYSTEM_COMMANDS }) as any,
  "commands/execute": async (input: any) =>
    executeMockSystemCommand(input, mock.mockCommandState) as any,
  "history/list": async () => previewSessions.map((s) => ({ ...s })) as any,
  "history/setFlags": async ({ id, ...flags }: any) => {
    const found = previewSessions.find((s) => s.sessionId === id);
    if (found) {
      Object.assign(found, flags);
    }
    return { ...found } as any;
  },
  "history/fork": async ({ id }: any) => {
    const source = previewSessions.find((s) => s.sessionId === id);
    const forked = {
      ...source,
      sessionId: `preview-fork-${Date.now()}`,
      title: `${source?.title ?? "Session"} (fork)`,
      dateCreated: new Date().toISOString(),
      pinned: false,
      archived: false,
    };
    previewSessions.unshift(forked);
    return { ...forked } as any;
  },
  "history/delete": async ({ id }: any) => {
    const index = previewSessions.findIndex((s) => s.sessionId === id);
    if (index >= 0) {
      previewSessions.splice(index, 1);
    }
    return undefined as any;
  },
  "history/load": async ({ id }: any) => {
    const found = previewSessions.find((s) => s.sessionId === id);
    return {
      sessionId: id,
      title: found?.title ?? "New Agent",
      workspaceDirectory: found?.workspaceDirectory ?? "/home/user/project",
      history: [],
    } as any;
  },
  "history/save": async () => undefined as any,
  "git/changes": async () => JSON.parse(JSON.stringify(previewGit)) as any,
  "git/stage": async ({ path }: any) => {
    const file = previewGit.files.find((f: any) => f.path === path);
    if (file) {
      file.indexStatus = file.indexStatus === "?" ? "A" : "M";
      file.worktreeStatus = " ";
      file.stagedAdditions += file.unstagedAdditions;
      file.stagedDeletions += file.unstagedDeletions;
      file.unstagedAdditions = 0;
      file.unstagedDeletions = 0;
    }
    return undefined as any;
  },
  "git/unstage": async ({ path }: any) => {
    const file = previewGit.files.find((f: any) => f.path === path);
    if (file) {
      file.indexStatus = " ";
      file.worktreeStatus = "M";
      file.unstagedAdditions += file.stagedAdditions;
      file.unstagedDeletions += file.stagedDeletions;
      file.stagedAdditions = 0;
      file.stagedDeletions = 0;
    }
    return undefined as any;
  },
  "git/revert": async ({ path }: any) => {
    previewGit.files = previewGit.files.filter((f: any) => f.path !== path);
    return undefined as any;
  },
  "git/checkoutBranch": async ({ branch }: any) => {
    previewGit.branch = branch;
    return undefined as any;
  },
  "workspace/listFiles": async ({ dir }: any) =>
    ({
      root: "/home/user/project",
      entries: dir
        ? [
            { name: "index.ts", path: `${dir}/index.ts`, isDirectory: false },
            { name: "README.md", path: `${dir}/README.md`, isDirectory: false },
          ]
        : [
            { name: "extensions", path: "extensions", isDirectory: true },
            { name: "core", path: "core", isDirectory: true },
            { name: "package.json", path: "package.json", isDirectory: false },
          ],
    }) as any,
  "vscode/openGitDiff": async () => undefined as any,
  "vscode/openEditorWindow": async () => undefined as any,
  "vscode/openTerminal": async () => undefined as any,
  "scheduled/list": async () =>
    [
      {
        id: "task-1",
        name: "Daily review",
        prompt: "Review yesterday's commits and summarize risks",
        workspace: "/home/user/project",
        permissionMode: "auto",
        enabled: true,
        cron: "0 9 * * mon-fri",
        timeZone: "Asia/Shanghai",
        missedPolicy: "skip",
        nextRunAt: "2026-12-21T01:00:00.000Z",
        lastRunAt: "2026-12-19T01:00:00.000Z",
      },
      {
        id: "task-2",
        name: "Dependency check",
        prompt: "Check for outdated dependencies",
        workspace: "/home/user/project",
        permissionMode: "plan",
        enabled: false,
        intervalMinutes: 1440,
        timeZone: "Asia/Shanghai",
        missedPolicy: "run-once",
      },
    ] as any,
  "scheduled/history": async () =>
    [
      {
        taskId: "task-1",
        taskName: "Daily review",
        startedAt: "2026-12-19T01:00:00.000Z",
        status: "succeeded",
        trigger: "schedule",
      },
    ] as any,
  "docs/getIndexedPages": async () => [] as any,
  "stats/getTokensPerDay": async () =>
    [
      { day: "2026-12-13", promptTokens: 12400, generatedTokens: 3200 },
      { day: "2026-12-14", promptTokens: 18500, generatedTokens: 5100 },
    ] as any,
  "stats/getTokensPerModel": async () =>
    [
      { model: "deepseek-flash", promptTokens: 30900, generatedTokens: 8300 },
    ] as any,
  // Workflow preview: panel list / confirm / stop / saved management work
  // against in-memory data; ?screen=workflow seeds the cards below.
  "workflow/list": async () =>
    ({
      runs: [
        {
          runId: "preview-run-running",
          name: "全面分析",
          status: "running",
          startedAt: Date.now() - 95_000,
          agentsStarted: 16,
          phases: [
            "后端全量构建与测试",
            "前端类型检查与构建",
            "并行评审与独立复核",
            "汇总去重全部发现",
            "撰写上线体检报告",
          ],
          usage: {
            promptTokens: 48200,
            completionTokens: 9100,
            costUsd: 0.043,
          },
        },
      ],
      saved: previewSavedWorkflows,
    }) as any,
  "workflow/start": async () => ({ runId: "preview-run-started" }) as any,
  "workflow/confirmResponse": async () => undefined as any,
  "workflow/stop": async () => undefined as any,
  "workflow/savedManage": async ({ action, name, scope }: any) => {
    if (action === "delete") {
      previewSavedWorkflows = previewSavedWorkflows.filter(
        (w) => !(w.name === name && w.scope === scope),
      );
    } else if (action === "promote" || action === "moveToProject") {
      previewSavedWorkflows = previewSavedWorkflows.map((w) =>
        w.name === name && w.scope === scope
          ? { ...w, scope: action === "promote" ? "global" : "project" }
          : w,
      );
    }
    return {
      saved: previewSavedWorkflows,
      script: action === "read" ? PREVIEW_WORKFLOW_SCRIPT : undefined,
    } as any;
  },
};

const PREVIEW_WORKFLOW_SCRIPT = [
  "export const meta = {",
  "  name: 'repo-audit',",
  "  description: 'Scan the repo, review findings, then fix them',",
  "  phases: ['Scan', 'Review', 'Fix'],",
  "};",
  "",
  "phase('Scan');",
  "const findings = await parallel([",
  "  () => agent('Scan src/ for dead code', { label: 'scan-src', agentType: 'Explore', model: 'deepseek-flash' }),",
  "  () => agent('Scan tests/ for gaps', { label: 'scan-tests', agentType: 'Explore' }),",
  "]);",
  "",
  "phase('Review');",
  "const verdict = await agent('Review findings: ' + findings.join('\\n'), {",
  "  label: 'reviewer', agentType: 'general-purpose',",
  "});",
  "",
  "phase('Fix');",
  "return await agent('Apply the approved fixes: ' + verdict, {",
  "  label: 'fixer', agentType: 'general-purpose', phase: 'Fix',",
  "});",
].join("\n");

let previewSavedWorkflows: any[] = [
  {
    name: "repo-audit",
    scope: "project",
    filePath: ".tnt/workflows/repo-audit.js",
    description: "Scan the repo, review findings, then fix them",
    phases: ["Scan", "Review", "Fix"],
  },
  {
    name: "nightly-deps",
    scope: "global",
    filePath: "~/.tnt/workflows/nightly-deps.js",
    description: "Check dependencies for updates",
    phases: ["Check"],
  },
];

const previewSettings: any = {
  language: "zh-CN",
  model: "deepseek-flash",
  models: [
    {
      name: "deepseek-flash",
      provider: "deepseek",
      model: "deepseek-chat",
      apiKey: { $secret: "deepseek" },
    },
    {
      name: "gpt-4o-mini",
      provider: "openai",
      model: "gpt-4o-mini",
      apiKey: { $plaintext: true },
    },
  ],
  permissions: {
    defaultMode: "auto",
    allow: ["Bash(git status*)"],
    deny: ["Bash(rm*)"],
  },
  ui: {
    fontSize: 14,
    codeWrap: true,
    submitWithCtrlEnter: true,
    usageSummary: "auto",
    newMessages: "steer",
    queuedMessages: "queue",
    showSessionTabs: true,
  },
  reasoningEffort: "high",
  telemetry: { enabled: true },
  autocomplete: { enabled: true, timeout: 500, debounce: 250 },
};
function previewSettingsPayload() {
  const src = (scope: string) => ({
    scope,
    kind: scope,
    path: `/preview/${scope}/settings.json`,
    readonly: false,
  });
  return {
    settings: previewSettings,
    sources: {
      language: src("user"),
      "permissions.defaultMode": src("user"),
      "permissions.allow": src("project"),
      "ui.fontSize": src("local"),
    },
    layers: [
      { ...src("user"), exists: true },
      { ...src("project"), exists: true },
      { ...src("local"), exists: false },
    ],
  };
}
{
  const payload = previewSettingsPayload();
  setSettingsMirror(
    payload.settings,
    [],
    payload.sources as any,
    payload.layers as any,
  );
}

const params = new URLSearchParams(window.location.search);
const screen = params.get("screen") ?? "chat";
// Preview-only theme override so the settings surface can be inspected in
// both editor themes without a VS Code host adding the body class.
const previewTheme = params.get("theme");
if (previewTheme === "light") {
  document.body.classList.add("vscode-light");
} else if (previewTheme === "dark") {
  document.body.classList.add("vscode-dark");
}

// ACP selector demo: ?screen=selector is an empty session (clicking the
// model pill opens the kernel level); &kernel=claude-code pre-selects the
// external kernel so the composer icon + dynamic options show.
if (screen === "selector" || screen === "icons") {
  store.dispatch(sessionSlice.actions.setKernels(MOCK_ACP_KERNELS));
  const kernel = params.get("kernel");
  if (kernel && kernel !== "tnt") {
    store.dispatch(
      sessionSlice.actions.setKernelSelection({
        kernelId: kernel,
        sessionState: {
          kernelId: kernel,
          configOptions: mockAcpConfigOptions(),
          modes: {
            currentModeId: "default",
            availableModes: [
              { id: "default", name: "Default" },
              { id: "plan", name: "Plan" },
            ],
          },
          agentName: "Claude Code",
        },
      }),
    );
  }
}
const tab =
  params.get("tab") ?? (screen === "general" ? "appearance" : "models");

const now = "2026-12-13T00:00:00.000Z";

// ?cards=1 seeds Todo / AskQuestion / Subagent tool calls plus a pending
// question docked above the composer, for card screenshots.
const cardToolStates =
  params.get("cards") === "1"
    ? [
        {
          toolCallId: "todo-1",
          toolCall: {
            id: "todo-1",
            type: "function",
            function: { name: "Todo", arguments: "{}" },
          },
          status: "done",
          parsedArgs: { action: "toggle", id: 2 },
          output: [
            {
              name: "Tool Result",
              description: "",
              content: `Toggled todo #2\n\ntnt-todo:${JSON.stringify({
                action: "toggle",
                todos: [
                  { id: 1, text: "读现有 permission 通道", done: true },
                  { id: 2, text: "实现 Todo 列表卡片", done: true },
                  { id: 3, text: "AskQuestion 卡片可答", done: false },
                  { id: 4, text: "截图验证", done: false },
                ],
                nextId: 5,
              })}`,
            },
          ],
        },
        {
          toolCallId: "ask-1",
          toolCall: {
            id: "ask-1",
            type: "function",
            function: { name: "AskQuestion", arguments: "{}" },
          },
          status: "done",
          parsedArgs: {
            question: "卡片样式跟随哪套主题？",
            options: ["编辑器主题变量", "硬编码暖色"],
          },
          output: [
            {
              name: "Tool Result",
              description: "",
              content: 'User selected option 1: "编辑器主题变量"',
            },
          ],
        },
        {
          toolCallId: "sub-1",
          toolCall: {
            id: "sub-1",
            type: "function",
            function: { name: "Subagent", arguments: "{}" },
          },
          status: "calling",
          parsedArgs: {
            subagent_name: "implementer",
            description: "实现 GUI 工具卡片",
            prompt: "…",
          },
        },
      ]
    : [];
function historyItem(role: "user" | "assistant", content: string, id: string) {
  return {
    message: { role, content, id },
    contextItems: [],
  };
}

if (screen !== "empty" && screen !== "selector" && screen !== "icons") {
  store.dispatch(
    sessionSlice.actions.newSession({
      sessionId: "preview-session",
      title: "帮我看一下这个项目，全面分析",
      history: [
        historyItem("user", "登录，我看看效果", "m1"),
        {
          ...historyItem(
            "assistant",
            "我在浏览器里完成登录，把真实后台打开给你看。",
            "m2",
          ),
          reasoning: {
            text: "先确认登录流程，再检查接口返回。\n然后总结需要修改的文件。",
            endAt: Date.now(),
          },
          toolCallStates: [
            ...(cardToolStates as any[]),
            {
              toolCallId: "t2",
              toolCall: {
                id: "t2",
                type: "function",
                function: {
                  name: "single_find_and_replace",
                  arguments: "{}",
                },
              },
              status: "done",
              parsedArgs: {
                filepath: "extensions/vscode/gui/src/pages/gui/Chat.tsx",
                old_string:
                  "const a = 1;\nconst b = 2;\nconst c = 3;\nconst d = 4;\nconst e = 5;\nconst f = 6;\n",
                new_string:
                  "const a = 10;\nconst b = 2;\nconst c = 30;\nconst d = 4;\nconst e = 50;\nconst f = 6;\nconst g = 7;\nconst h = 8;\nconst i = 9;\n",
              },
            },
            {
              toolCallId: "t3",
              toolCall: {
                id: "t3",
                type: "function",
                function: {
                  name: "multi_edit",
                  arguments: "{}",
                },
              },
              status: "done",
              parsedArgs: {
                filepath: "extensions/vscode/gui/src/styles/agent-pane.css",
                edits: [
                  {
                    old_string: "color: red;\nbackground: black;\n",
                    new_string:
                      "color: green;\nbackground: black;\nmargin: 0;\n",
                  },
                ],
              },
            },
            {
              toolCallId: "t1",
              toolCall: {
                id: "t1",
                type: "function",
                function: {
                  name: "run_terminal_command",
                  arguments: JSON.stringify({
                    command: "get a fresh login session",
                  }),
                },
              },
              status: "done",
              parsedArgs: { command: "get a fresh login session" },
              output: [
                {
                  name: "Terminal",
                  description: "",
                  content: "login ok: 开发管理员 ['ADMIN'] expires in 900",
                  status: "done",
                  hidden: false,
                },
              ],
            },
          ],
        } as any,
      ],
      mode: "agent",
    } as any),
  );
}
if (params.get("surface") === "agent") {
  // Mock run states so status dots / running counter are visible.
  store.dispatch(
    sessionSlice.actions.engineEventReceived({
      type: "turn.started",
      sessionId: "preview-2",
      turnId: "preview-turn",
      seq: 1,
      timestamp: Date.now(),
      model: "deepseek-flash",
      historyLength: 0,
    } as any),
  );
  store.dispatch(
    sessionSlice.actions.engineEventReceived({
      type: "turn.failed",
      sessionId: "preview-4",
      turnId: "preview-turn-2",
      seq: 1,
      timestamp: Date.now(),
      message: "preview failure",
    } as any),
  );
}
// Tool aggregation: consecutive text-free tool steps with a leading thought
// collapse into one line, split by the assistant text in between.
if (screen === "tool-aggregation") {
  const toolState = (
    id: string,
    name: string,
    status: string,
    parsedArgs: Record<string, unknown>,
  ) => ({
    toolCallId: id,
    toolCall: {
      id,
      type: "function",
      function: { name, arguments: JSON.stringify(parsedArgs) },
    },
    status,
    parsedArgs,
    output: [{ name: "Tool Result", description: "", content: `${id} output` }],
  });
  const shellRun = Array.from({ length: 20 }, (_, i) =>
    toolState(`sh${i}`, "run_terminal_command", i === 19 ? "errored" : "done", {
      command: `git log --oneline -${i + 1}`,
    }),
  );
  store.dispatch(
    sessionSlice.actions.newSession({
      sessionId: "preview-tool-aggregation",
      title: "工具聚合",
      history: [
        historyItem("user", "帮我摸清这个仓库的分支和 PR 情况", "u1"),
        historyItem(
          "assistant",
          "I'll first orient myself in the repo: branches, remotes, and PR metadata.",
          "a1",
        ),
        {
          ...historyItem("assistant", "", "a2"),
          reasoning: {
            text: "先看分支与远端，再逐个核对 PR 元数据。",
            active: false,
            startAt: Date.now() - 216_000,
            endAt: Date.now(),
          },
          toolCallStates: [
            toolState("r1", "read_file", "done", { filepath: "README.md" }),
            toolState("l1", "ls", "done", { dirPath: "extensions" }),
          ],
        },
        {
          ...historyItem("assistant", "", "a3"),
          toolCallStates: shellRun,
        },
        historyItem("assistant", "Advising using group/one", "a4"),
        {
          ...historyItem("assistant", "", "a5"),
          reasoning: {
            text: "再搜一下聚合相关的现有实现。",
            active: false,
            startAt: Date.now() - 131_000,
            endAt: Date.now(),
          },
          toolCallStates: [
            toolState("g1", "grep_search", "done", { query: "toolCallStates" }),
            ...Array.from({ length: 8 }, (_, i) =>
              toolState(`s${i}`, "run_terminal_command", "done", {
                command: `grep -rn pattern${i} src`,
              }),
            ),
          ],
        },
        historyItem("assistant", "摸清了，结论如下。", "a6"),
      ],
      mode: "agent",
    } as any),
  );
}

// ?screen=codemode — a Code script call with its inner calls aggregated as
// sub-rows, for screenshots.
if (screen === "codemode") {
  const child = (
    id: string,
    name: string,
    status: string,
    parsedArgs: object,
    content: string,
  ) => ({
    toolCallId: id,
    toolCall: {
      id,
      type: "function",
      function: { name, arguments: JSON.stringify(parsedArgs) },
    },
    status,
    parsedArgs,
    output: [{ name: "Tool Result", description: "result", content }],
  });
  store.dispatch(
    sessionSlice.actions.newSession({
      sessionId: "preview-codemode",
      title: "Code Mode",
      history: [
        historyItem("user", "哪些文件引用了 runCodeScript？", "c1"),
        {
          ...historyItem(
            "assistant",
            "core/codemode/runner.ts 定义它，extensions/cli/src/tools/codeMode.ts 是唯一调用方。",
            "c2",
          ),
          toolCallStates: [
            {
              toolCallId: "code-1",
              toolCall: {
                id: "code-1",
                type: "function",
                function: {
                  name: "Code",
                  arguments: JSON.stringify({
                    script:
                      "const hits = await tools.Search({ pattern: 'runCodeScript' }); …",
                  }),
                },
              },
              status: "done",
              parsedArgs: {
                script:
                  "const hits = await tools.Search({ pattern: 'runCodeScript' }); …",
              },
              output: [
                {
                  name: "Tool Result",
                  description: "result",
                  content:
                    "2 files\n[Code: 3 calls, intermediate 4210 chars, returned 96 chars, filter ratio 43.85x, 812ms]",
                },
              ],
              childToolCallStates: [
                child(
                  "code-1-0",
                  "Search",
                  "done",
                  { pattern: "runCodeScript" },
                  "core/codemode/runner.ts:96\nextensions/cli/src/tools/codeMode.ts:118",
                ),
                child(
                  "code-1-1",
                  "Read",
                  "done",
                  { filepath: "core/codemode/runner.ts" },
                  "1\timport { executeWorkflowScript } …",
                ),
                child(
                  "code-1-2",
                  "Fetch",
                  "canceled",
                  { url: "https://example.com/docs" },
                  "permission denied for Fetch (user)",
                ),
              ],
            },
          ],
        } as any,
      ],
      mode: "agent",
    } as any),
  );
}
store.dispatch(
  sessionSlice.actions.setMessageTimestamp({
    id: "m2",
    timestamp: Date.now() - 10_000,
  }),
);
if (params.get("cards") === "1") {
  store.dispatch(
    sessionSlice.actions.engineEventReceived({
      type: "tool.started",
      sessionId: "preview-session",
      turnId: "preview-turn",
      seq: 1,
      timestamp: Date.now() - 42_000,
      toolCallId: "sub-1",
      toolName: "Subagent",
    } as any),
  );
  store.dispatch(
    sessionSlice.actions.engineEventReceived({
      type: "question.requested",
      sessionId: "preview-session",
      turnId: "preview-turn",
      seq: 2,
      timestamp: Date.now(),
      requestId: "quiz-preview",
      question: "截图用深色还是浅色主题？",
      options: ["深色", "浅色"],
      questions: [
        {
          question: "截图用深色还是浅色主题？",
          options: ["深色", "浅色"],
          header: "主题",
        },
        {
          question: "附带验证哪些状态？",
          options: ["折叠", "多选", "自由输入"],
          multiSelect: true,
          header: "状态",
        },
      ],
    } as any),
  );
}
store.dispatch(sessionSlice.actions.setContextPercentage(0.189));
store.dispatch(
  sessionSlice.actions.setTokenBreakdown({
    systemPrompt: 2100,
    tools: 11400,
    mcp: 7500,
    skills: 7700,
    conversation: 63300,
    used: 94500,
    available: 500000,
    contextLength: 500000,
  }),
);

// ?screen=workflow — confirm card + running timeline in the chat stream,
// for screenshots. The panel (navbar button) lists the saved workflows.
if (screen === "workflow") {
  // ?direction=vertical|horizontal seeds the persisted preference so both
  // timeline directions can be screenshot-verified.
  const directionParam = params.get("direction");
  if (directionParam === "vertical" || directionParam === "horizontal") {
    localStorage.setItem(
      "ui.workflowDirection",
      JSON.stringify(directionParam),
    );
  }
  const startedAt = Date.now() - 95_000;
  store.dispatch(
    workflowListReceived({ runs: [], saved: previewSavedWorkflows }),
  );
  store.dispatch(
    workflowEventReceived({
      runId: "preview-run-confirm",
      event: {
        type: "confirm_requested",
        plan: {
          meta: {
            name: "repo-audit",
            description: "Scan the repo, review findings, then fix them",
            phases: ["Scan", "Review", "Fix"],
          },
          limits: { concurrency: 4, maxAgents: 50, budgetUsd: 2 },
          scriptPreview: PREVIEW_WORKFLOW_SCRIPT.slice(0, 200),
          script: PREVIEW_WORKFLOW_SCRIPT,
        },
      },
    }),
  );
  const send = (event: any) =>
    store.dispatch(
      workflowEventReceived({ runId: "preview-run-running", event }),
    );
  // Five-phase run for the timeline card: two finished phases, a wide
  // parallel review phase (12 subagents, folded past five chips), then
  // two pending phases.
  const phases = [
    "后端全量构建与测试",
    "前端类型检查与构建",
    "并行评审与独立复核",
    "汇总去重全部发现",
    "撰写上线体检报告",
  ];
  send({
    type: "run_started",
    runId: "preview-run-running",
    meta: { name: "全面分析", phases },
    timestamp: startedAt,
  });
  const agent = (
    id: string,
    label: string,
    agentType: string,
    at: number,
    outcome: "done" | "running" | "failed",
  ) => {
    send({
      type: "agent_started",
      id,
      label,
      agentType,
      timestamp: startedAt + at,
    });
    send({
      type: "agent_progress",
      id,
      model: "deepseek-flash",
      sessionId: `preview-child-${id}`,
      timestamp: startedAt + at + 1000,
    });
    send({
      type: "agent_progress",
      id,
      toolCall: { id: `${id}-t1`, name: "Read", status: "completed" },
      outputDelta: `正在检查 ${label} 的高风险路径，先读权限与边界代码。\n`,
      timestamp: startedAt + at + 6000,
    });
    if (outcome === "done") {
      send({
        type: "agent_finished",
        id,
        model: "deepseek-flash",
        sessionId: `preview-child-${id}`,
        toolCalls: [
          { id: `${id}-t1`, name: "Read", status: "completed" },
          { id: `${id}-t2`, name: "Search", status: "completed" },
        ],
        usage: { promptTokens: 8200, completionTokens: 1400, costUsd: 0.006 },
        timestamp: startedAt + at + 20_000,
      });
    } else if (outcome === "failed") {
      send({
        type: "agent_failed",
        id,
        error: "context window exceeded",
        usage: { promptTokens: 3100, completionTokens: 200, costUsd: 0.002 },
        timestamp: startedAt + at + 15_000,
      });
    } else {
      // Running but silent since +6s: reads as idle at screenshot time.
      send({
        type: "agent_progress",
        id,
        toolCall: { id: `${id}-t2`, name: "Search", status: "running" },
        outputDelta: "已定位三处可疑调用，正在逐一核对调用方。\n",
        timestamp: startedAt + at + 6000,
      });
    }
  };
  send({ type: "phase", title: phases[0], timestamp: startedAt + 1000 });
  agent("b1", "脚本", "general-purpose", 2000, "done");
  send({ type: "phase", title: phases[1], timestamp: startedAt + 24_000 });
  agent("f1", "脚本", "general-purpose", 25_000, "done");
  agent("f2", "类型检查", "general-purpose", 25_500, "done");
  agent("f3", "构建验证", "general-purpose", 26_000, "done");
  send({ type: "phase", title: phases[2], timestamp: startedAt + 48_000 });
  const reviewers: [string, "done" | "running" | "failed"][] = [
    ["评审员·网关与安全", "done"],
    ["评审员·身份与租户", "done"],
    ["评审员·目录与订阅", "done"],
    ["评审员·支付与账单", "done"],
    ["评审员·用量与权益", "done"],
    ["评审员·Webhook 与通知", "done"],
    ["评审员·数据迁移", "done"],
    ["评审员·可观测性", "done"],
    ["评审员·性能与容量", "running"],
    ["评审员·前端体验", "running"],
    ["评审员·部署与回滚", "running"],
    ["评审员·合规与审计", "failed"],
  ];
  reviewers.forEach(([label, outcome], i) =>
    agent(`r${i + 1}`, label, "Explore", 49_000 + i * 800, outcome),
  );
  send({
    type: "log",
    message:
      "发现清单已写入 docs/audit/findings.md，报告草稿 docs/audit/report.md",
    timestamp: startedAt + 80_000,
  });
  if (params.get("panel") === "1") {
    store.dispatch(setWorkflowPanelOpen(true));
  }
  if (params.get("detail") === "1") {
    // Screenshot aid: open the running reviewer's detail layer.
    setTimeout(() => {
      // The running reviewers sit behind the folded "N more" chip.
      const more = [...document.querySelectorAll("button")].find((el) =>
        /\d+ more|还有/.test(el.textContent ?? ""),
      );
      more?.click();
      setTimeout(() => {
        const chip = [...document.querySelectorAll("button")].find((el) =>
          el.textContent?.includes("评审员·性能与容量"),
        );
        chip?.click();
        chip?.scrollIntoView({ block: "center" });
      }, 300);
    }, 600);
  }
}

const initialEntry =
  screen === "meeting"
    ? "/meeting"
    : screen === "history"
      ? "/history"
      : screen === "stats"
        ? "/stats"
        : screen === "settings" || screen === "general" || params.get("tab")
          ? `/?tab=${tab}`
          : "/";

const PreviewDialogs = () => {
  const showDialog = useSelector((state: any) => state.ui.showDialog);
  const dialogMessage = useSelector((state: any) => state.ui.dialogMessage);
  return (
    <TextDialog
      showDialog={showDialog}
      onEnter={() => store.dispatch(setShowDialog(false))}
      onClose={() => store.dispatch(setShowDialog(false))}
      message={dialogMessage}
    />
  );
};

const Wrapper = ({ children }: { children: React.ReactNode }) => (
  <MemoryRouter initialEntries={[initialEntry]}>
    <IdeMessengerProvider messenger={mock}>
      <Provider store={store}>
        <AuthProvider>
          <MainEditorProvider>{children}</MainEditorProvider>
        </AuthProvider>
      </Provider>
    </IdeMessengerProvider>
  </MemoryRouter>
);

// Screenshot aid: `&expand=1` opens the first tool aggregate line.
if (params.get("expand")) {
  setTimeout(() => {
    document.querySelector<HTMLButtonElement>(".agent-group-header")?.click();
  }, 600);
}

ReactDOM.createRoot(document.getElementById("root")!).render(
  <React.StrictMode>
    <Wrapper>
      {screen === "icons" ? (
        <div style={{ padding: 24, display: "grid", gap: 16 }}>
          <div style={{ display: "flex", gap: 12, flexWrap: "wrap" }}>
            {AGENT_ROLES.map((role) => (
              <figure key={role} style={{ margin: 0, textAlign: "center" }}>
                <AgentAvatar role={role} size={56} />
                <figcaption style={{ fontSize: 12 }}>{role}</figcaption>
              </figure>
            ))}
          </div>
          <div style={{ display: "flex", gap: 16, alignItems: "center" }}>
            <WorkflowIcon size={32} />
            <KernelIcon kernelId="tnt" name="TNT" size={32} />
            <KernelIcon kernelId="claude-code" name="Claude Code" size={32} />
            <KernelIcon kernelId="codex" name="Codex" size={32} />
            <KernelIcon kernelId="gemini" name="Gemini" size={32} />
            <KernelIcon kernelId="custom" name="Custom ACP" size={32} />
          </div>
          <Chat />
        </div>
      ) : screen === "meeting" ? (
        <MeetingPage />
      ) : screen === "automation" ? (
        <Automation />
      ) : screen === "history" ? (
        <HistoryPage />
      ) : screen === "stats" ? (
        <Stats />
      ) : screen === "settings" || screen === "general" || params.get("tab") ? (
        <>
          <PreviewDialogs />
          <ConfigPage />
        </>
      ) : params.get("surface") === "agent" ? (
        <div style={{ height: "100vh" }}>
          <AgentWindowShell>
            <Chat />
          </AgentWindowShell>
        </div>
      ) : (
        <Chat />
      )}
    </Wrapper>
  </React.StrictMode>,
);
