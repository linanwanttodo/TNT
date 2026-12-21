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
import { ENGINE_BUILTIN_TOOLS } from "./util/builtinTools";
import { setSettingsMirror } from "./util/settingsMirror";

const model = {
  model: "deepseek-flash",
  provider: "deepseek",
  underlyingProviderName: "deepseek",
  title: "deepseek-flash",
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
};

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
const tab =
  params.get("tab") ?? (screen === "general" ? "appearance" : "models");

const now = "2026-12-13T00:00:00.000Z";
function historyItem(role: "user" | "assistant", content: string, id: string) {
  return {
    message: { role, content, id },
    contextItems: [],
  };
}

if (screen !== "empty") {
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

store.dispatch(
  sessionSlice.actions.setMessageTimestamp({
    id: "m2",
    timestamp: Date.now() - 10_000,
  }),
);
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
      {screen === "meeting" ? (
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
