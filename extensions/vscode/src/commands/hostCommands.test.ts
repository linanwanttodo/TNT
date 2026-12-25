import type { Session } from "core";
import { describe, expect, it } from "vitest";

import {
  executeHostCommand,
  listHostCommands,
  selectSessionModel,
  sessionToMarkdown,
  type HostCommandDeps,
} from "./hostCommands";

function makeDeps(session: Session): HostCommandDeps & { saved: Session[] } {
  const saved: Session[] = [];
  return {
    saved,
    loadSession: () => session,
    sessionExists: () => true,
    saveSession: (next) => {
      saved.push(next);
    },
    getConfigSummary: async () => ({
      modelTitle: "Test Model",
      model: "test-model",
      provider: "test",
      contextLength: 128_000,
      slashCommandNames: ["review"],
      models: [
        { title: "Test Model", model: "test-model", provider: "test" },
        {
          title: "DeepSeek Flash",
          model: "deepseek-flash",
          provider: "deepseek",
        },
        { title: "DeepSeek Pro", model: "deepseek-pro", provider: "deepseek" },
      ],
      mcpServers: [{ name: "filesystem", status: "connected" }],
    }),
    listSessions: () => [
      { sessionId: "session-1", title: "Current chat" },
      { sessionId: "session-2", title: "Fix login bug" },
      { sessionId: "session-3", title: "Fix logout bug" },
      {
        sessionId: "child-1",
        title: "Explore repo",
        parentSessionId: "session-1",
        subagentType: "Explore",
      },
    ],
    listPlugins: () => ({
      plugins: [
        { id: "p1", name: "Formatter", version: "1.0.0", enabled: true },
      ],
    }),
    listJobs: () => [],
    isTurnRunning: () => false,
    compactSession: async (session) => {
      session.history = session.history.slice(0, 1);
      return { historyLength: 1 };
    },
    exportSession: async (_session, format) => ({
      path: `/tmp/export.${format === "json" ? "json" : "md"}`,
    }),
    workspaceRoot: "/workspace",
    uiLanguage: "en",
    hostVersion: "1.95.0",
    management: makeManagement(),
  };
}

function makeManagement() {
  const rules = { allow: ["Read"], ask: [] as string[], deny: [] as string[] };
  const configValues = new Map<string, unknown>([["locale", "en"]]);
  let memoryEnabled = true;
  const hooks = [
    {
      event: "PreToolUse",
      matcher: "Bash",
      target: "check.sh",
      source: "/home/user/.tnt/settings.json",
      enabled: true,
    },
  ];
  const skills = [
    {
      name: "review",
      description: "Review code",
      scope: "workspace",
      path: "/w/.tnt/skills/review/SKILL.md",
      enabled: true,
    },
  ];
  const agents = [
    {
      name: "Explore",
      description: "Explore code",
      source: "builtin",
      enabled: true,
    },
  ];
  return {
    plugins: {
      manage: async (request: any) => {
        switch (request.action) {
          case "search":
            return {
              status: "ok" as const,
              results: [
                {
                  id: "beta@official",
                  name: "beta",
                  marketplace: "official",
                  source: "github: acme/beta",
                  installed: false,
                },
              ],
            };
          case "previewInstall":
            return request.id.startsWith("beta")
              ? {
                  status: "ok" as const,
                  preview: {
                    id: "beta@official",
                    name: "beta",
                    marketplace: "official",
                    version: "2.0.0",
                    source: "github: acme/beta",
                    componentTypes: ["hooks"],
                    dependencies: [],
                    alreadyInstalled: false,
                  },
                }
              : {
                  status: "error" as const,
                  error: `No plugin named "${request.id}"`,
                };
          case "install":
            return request.confirmed
              ? { status: "ok" as const, message: `Installed ${request.id}.` }
              : { status: "error" as const, error: "not confirmed" };
          case "uninstall":
            return {
              status: "ok" as const,
              message: `Uninstalled ${request.id}.`,
            };
          case "setEnabled":
            return {
              status: "ok" as const,
              message: `${request.enabled ? "Enabled" : "Disabled"} ${request.id}.`,
            };
          default:
            return { status: "error" as const, error: "unknown" };
        }
      },
    },
    mcp: {
      manage: async (request: any) => {
        switch (request.action) {
          case "list":
            return {
              status: "ok" as const,
              servers: [
                { name: "filesystem", target: "npx server-fs", enabled: true },
              ],
            };
          case "search":
            return {
              status: "ok" as const,
              results: [
                {
                  name: "github",
                  title: "GitHub",
                  description: "Repos",
                  origin: "curated" as const,
                  installed: false,
                },
              ],
            };
          case "previewInstall":
            return {
              status: "ok" as const,
              preview: {
                name: request.name,
                title: "GitHub",
                description: "Repos",
                origin: "curated" as const,
                target: "npx -y server-github",
                envKeys: ["GITHUB_TOKEN"],
                alreadyInstalled: false,
              },
            };
          case "install":
            return request.confirmed
              ? {
                  status: "ok" as const,
                  message: `Installed MCP server ${request.name}.`,
                }
              : { status: "error" as const, error: "not confirmed" };
          case "remove":
            return {
              status: "ok" as const,
              message: `Removed MCP server ${request.name}.`,
            };
          case "setEnabled":
            return {
              status: "ok" as const,
              message: `${request.enabled ? "Enabled" : "Disabled"} MCP server ${request.name}.`,
            };
          default:
            return { status: "error" as const, error: "unknown" };
        }
      },
    },
    permissions: {
      list: () => ({ ...rules, settingsPath: "/home/user/.tnt/settings.json" }),
      addRule: async (list: "allow" | "ask" | "deny", rule: string) => {
        rules[list].push(rule);
      },
      removeRule: async (list: "allow" | "ask" | "deny", rule: string) => {
        const index = rules[list].indexOf(rule);
        if (index < 0) return false;
        rules[list].splice(index, 1);
        return true;
      },
    },
    config: {
      entries: () =>
        ["locale", "defaultMode"].map((key) => ({
          key,
          value: configValues.get(key),
          description: `${key} description`,
        })),
      get: (key: string) =>
        ["locale", "defaultMode"].includes(key)
          ? {
              key,
              value: configValues.get(key),
              description: `${key} description`,
            }
          : undefined,
      set: (key: string, rawValue: string) => {
        configValues.set(key, rawValue);
        return { key, value: rawValue };
      },
      unset: (key: string) => configValues.delete(key),
    },
    memory: {
      list: () => [
        {
          label: "global",
          path: "/home/user/.tnt/TNT.md",
          exists: true,
          bytes: 12,
        },
        { label: "project", path: "/workspace/.tnt/TNT.md", exists: false },
      ],
      enabled: () => memoryEnabled,
      setEnabled: (enabled: boolean) => {
        memoryEnabled = enabled;
      },
    },
    hooks: {
      list: () => ({ disabledAll: false, entries: hooks }),
      setDisabledAll: () => {},
      setHookEnabled: (index: number, enabled: boolean) => {
        const hook = hooks[index - 1];
        if (!hook) return undefined;
        hook.enabled = enabled;
        return { event: hook.event, target: hook.target };
      },
    },
    skills: {
      list: async () => skills,
      setEnabled: async (name: string, enabled: boolean) => {
        const skill = skills.find((entry) => entry.name === name);
        if (!skill) return false;
        skill.enabled = enabled;
        return true;
      },
    },
    agents: {
      list: () => agents,
      setEnabled: (name: string, enabled: boolean) => {
        const agent = agents.find((entry) => entry.name === name);
        if (!agent) return false;
        agent.enabled = enabled;
        return true;
      },
    },
  };
}

function makeSession(extra: Partial<Session> = {}): Session {
  return {
    sessionId: "session-1",
    title: "Old title",
    workspaceDirectory: "/workspace",
    history: [],
    ...extra,
  } as Session;
}

describe("listHostCommands", () => {
  it("returns the implemented subset without CLI-only commands", () => {
    const names = listHostCommands().map((cmd) => cmd.name);
    expect(names.sort()).toEqual(
      [
        "agents",
        "clear",
        "compact",
        "config",
        "context",
        "cost",
        "export",
        "goal",
        "help",
        "hooks",
        "info",
        "init",
        "jobs",
        "language",
        "mcp",
        "memory",
        "model",
        "permissions",
        "plan",
        "plugins",
        "resume",
        "sessions",
        "skills",
        "subagents",
        "title",
        "todos",
      ].sort(),
    );
    // /rename rides along as the /title alias so hand-typed input is
    // recognised instead of reaching the model.
    expect(
      listHostCommands().find((cmd) => cmd.name === "title")?.aliases,
    ).toContain("rename");
    expect(names).not.toContain("theme");
    expect(names).not.toContain("ide");
    expect(names).not.toContain("exit");
  });
});

describe("executeHostCommand", () => {
  it("help lists system and config prompt commands", async () => {
    const result = await executeHostCommand(
      { name: "help", args: [], sessionId: "session-1" },
      makeDeps(makeSession()),
    );
    expect(result.type).toBe("message");
    if (result.type === "message") {
      expect(result.localOnly).toBe(true);
      expect(result.text).toContain("/clear");
      expect(result.text).toContain("/review");
    }
  });

  it("clear is a sessionOp", async () => {
    await expect(
      executeHostCommand(
        { name: "clear", args: [], sessionId: "session-1" },
        makeDeps(makeSession()),
      ),
    ).resolves.toEqual({ type: "sessionOp", op: "clear" });
  });

  it("init expands to a prompt", async () => {
    const result = await executeHostCommand(
      { name: "init", args: [], sessionId: "session-1" },
      makeDeps(makeSession()),
    );
    expect(result.type).toBe("prompt");
    if (result.type === "prompt") {
      expect(result.text).toContain("AGENTS.md");
      expect(result.text).toContain(".tnt/rules/review.md");
    }
  });

  it("title shows, sets and persists; rename is an alias", async () => {
    const session = makeSession();
    const deps = makeDeps(session);

    const shown = await executeHostCommand(
      { name: "title", args: [], sessionId: "session-1" },
      deps,
    );
    expect(shown.type === "message" && shown.text).toContain("Old title");

    const set = await executeHostCommand(
      { name: "rename", args: ["New", "title"], sessionId: "session-1" },
      deps,
    );
    expect(set.type === "message" && set.text).toContain("New title");
    expect(session.title).toBe("New title");
    expect(deps.saved).toHaveLength(1);
  });

  it("goal shows, sets and clears", async () => {
    const session = makeSession();
    const deps = makeDeps(session);

    await executeHostCommand(
      { name: "goal", args: ["Ship", "it"], sessionId: "session-1" },
      deps,
    );
    expect(session.goal).toBe("Ship it");

    const shown = await executeHostCommand(
      { name: "goal", args: [], sessionId: "session-1" },
      deps,
    );
    expect(shown.type === "message" && shown.text).toContain("Ship it");

    await executeHostCommand(
      { name: "goal", args: ["clear"], sessionId: "session-1" },
      deps,
    );
    expect(session.goal).toBeUndefined();
  });

  it("cost and info only report data that exists", async () => {
    const noUsage = await executeHostCommand(
      { name: "cost", args: [], sessionId: "session-1" },
      makeDeps(makeSession()),
    );
    expect(noUsage.type === "message" && noUsage.text).toContain(
      "No usage recorded",
    );

    const session = makeSession({
      usage: {
        promptTokens: 1000,
        completionTokens: 200,
        totalCost: 0.0123,
        promptTokensDetails: { cachedTokens: 500 },
      } as Session["usage"],
    });
    const cost = await executeHostCommand(
      { name: "cost", args: [], sessionId: "session-1" },
      makeDeps(session),
    );
    expect(cost.type === "message" && cost.text).toContain("1,000");
    expect(cost.type === "message" && cost.text).toContain("$0.0123");

    const info = await executeHostCommand(
      { name: "info", args: [], sessionId: "session-1" },
      makeDeps(session),
    );
    expect(info.type === "message" && info.text).toContain("Test Model");
    expect(info.type === "message" && info.text).toContain("/workspace");
  });

  it("todos replays the latest Todo payload from history", async () => {
    const payload = JSON.stringify({
      action: "add",
      todos: [
        { id: 1, text: "First", done: true },
        { id: 2, text: "Second", done: false },
      ],
      nextId: 3,
    });
    const session = makeSession({
      history: [
        {
          message: { role: "assistant", content: "" },
          contextItems: [],
          toolCallStates: [
            {
              toolCallId: "t1",
              toolCall: {
                id: "t1",
                type: "function",
                function: { name: "Todo", arguments: "{}" },
              },
              status: "done",
              parsedArgs: {},
              output: [
                {
                  name: "Todo",
                  description: "",
                  content: `list\n\ntnt-todo:${payload}`,
                },
              ],
            },
          ],
        },
      ] as Session["history"],
    });
    const result = await executeHostCommand(
      { name: "todos", args: [], sessionId: "session-1" },
      makeDeps(session),
    );
    expect(result.type === "message" && result.text).toContain("[x] #1 First");
    expect(result.type === "message" && result.text).toContain("[ ] #2 Second");
  });

  it("language validates without pretending to switch host-side", async () => {
    const deps = makeDeps(makeSession());
    const shown = await executeHostCommand(
      { name: "language", args: [], sessionId: "session-1" },
      deps,
    );
    expect(shown.type === "message" && shown.text).toContain("/language en");

    const bad = await executeHostCommand(
      { name: "language", args: ["fr"], sessionId: "session-1" },
      deps,
    );
    expect(bad.type).toBe("error");
  });

  it("unknown names return none; CLI-only and unshipped builtins error locally", async () => {
    const deps = makeDeps(makeSession());
    await expect(
      executeHostCommand({ name: "usr", args: ["/bin"] }, deps),
    ).resolves.toEqual({ type: "none" });
    const theme = await executeHostCommand({ name: "theme", args: [] }, deps);
    expect(theme.type).toBe("error");
    if (theme.type === "error") {
      expect(theme.message).toContain("only available in the CLI");
    }
    const brief = await executeHostCommand({ name: "brief", args: [] }, deps);
    expect(brief.type).toBe("error");
  });

  it("model with no argument opens the picker; with an argument switches", async () => {
    const deps = makeDeps(makeSession());
    await expect(
      executeHostCommand({ name: "model", args: [] }, deps),
    ).resolves.toEqual({
      type: "hostAction",
      action: { kind: "openPicker", picker: "model" },
    });
    await expect(
      executeHostCommand({ name: "model", args: ["flash"] }, deps),
    ).resolves.toEqual({
      type: "stateChange",
      change: { kind: "model", modelTitle: "DeepSeek Flash" },
    });
    const ambiguous = await executeHostCommand(
      { name: "model", args: ["deepseek"] },
      deps,
    );
    expect(ambiguous.type).toBe("error");
    if (ambiguous.type === "error") {
      expect(ambiguous.message).toContain("DeepSeek Flash");
      expect(ambiguous.message).toContain("DeepSeek Pro");
    }
    const missing = await executeHostCommand(
      { name: "model", args: ["nope"] },
      deps,
    );
    expect(missing.type).toBe("error");
    if (missing.type === "error") {
      expect(missing.message).toContain("Test Model");
    }
  });

  it("resume opens the history picker bare and loads by fuzzy title", async () => {
    const deps = makeDeps(makeSession());
    await expect(
      executeHostCommand({ name: "resume", args: [] }, deps),
    ).resolves.toEqual({
      type: "hostAction",
      action: { kind: "openPicker", picker: "session" },
    });
    await expect(
      executeHostCommand({ name: "resume", args: ["login"] }, deps),
    ).resolves.toEqual({
      type: "sessionOp",
      op: "load",
      sessionId: "session-2",
    });
    const ambiguous = await executeHostCommand(
      { name: "resume", args: ["fix"] },
      deps,
    );
    expect(ambiguous.type).toBe("error");
    const listed = await executeHostCommand(
      { name: "sessions", args: [] },
      deps,
    );
    expect(listed.type === "message" && listed.text).toContain("Fix login bug");
    // Child sessions stay out of /resume and /sessions.
    expect(listed.type === "message" && listed.text).not.toContain(
      "Explore repo",
    );
  });

  it("compact refuses while a turn is running and reports stateChange", async () => {
    const session = makeSession({
      history: [
        { message: { role: "user", content: "hi" } },
        { message: { role: "assistant", content: "hello" } },
      ] as Session["history"],
    });
    const running = {
      ...makeDeps(session),
      isTurnRunning: () => true,
    };
    const refused = await executeHostCommand(
      { name: "compact", args: [], sessionId: "session-1" },
      running,
    );
    expect(refused.type).toBe("error");
    if (refused.type === "error") {
      expect(refused.message).toContain("turn is running");
    }

    const done = await executeHostCommand(
      { name: "compact", args: [], sessionId: "session-1" },
      makeDeps(session),
    );
    expect(done.type).toBe("stateChange");
    if (done.type === "stateChange") {
      expect(done.change.kind).toBe("compacted");
      expect(done.change.historyLength).toBe(1);
      // The stored history is overwritten by the summary; the message
      // must not claim the full transcript remains on disk.
      expect(done.change.message).not.toContain("stays on disk");
      expect(done.change.message).toContain("no longer in this session");
    }
  });

  it("compact forwards its instructions to the host compactor", async () => {
    const session = makeSession({
      history: [
        { message: { role: "user", content: "hi" } },
        { message: { role: "assistant", content: "hello" } },
      ] as Session["history"],
    });
    const seen: (string | undefined)[] = [];
    const deps = {
      ...makeDeps(session),
      compactSession: async (_session: Session, instructions?: string) => {
        seen.push(instructions);
        return { historyLength: 1 };
      },
    };

    await executeHostCommand(
      {
        name: "compact",
        args: ["focus", "on", "the", "tests"],
        sessionId: "session-1",
      },
      deps,
    );
    await executeHostCommand(
      { name: "compact", args: [], sessionId: "session-1" },
      deps,
    );
    // Given instructions arrive joined; none arrive as undefined, not
    // as an empty string the prompt would have to guess about.
    expect(seen).toEqual(["focus on the tests", undefined]);
  });

  it("plugins and mcp open real config sections; list prints real data", async () => {
    const deps = makeDeps(makeSession());
    await expect(
      executeHostCommand({ name: "plugins", args: [] }, deps),
    ).resolves.toEqual({
      type: "hostAction",
      action: { kind: "openConfig", tab: "plugins" },
    });
    await expect(
      executeHostCommand({ name: "mcp", args: [] }, deps),
    ).resolves.toEqual({
      type: "hostAction",
      action: { kind: "openConfig", tab: "mcp" },
    });
    const plugins = await executeHostCommand(
      { name: "plugins", args: ["list"] },
      deps,
    );
    expect(plugins.type === "message" && plugins.text).toContain("Formatter");
    const mcp = await executeHostCommand({ name: "mcp", args: ["list"] }, deps);
    expect(mcp.type === "message" && mcp.text).toContain("filesystem");
    const bad = await executeHostCommand(
      { name: "plugins", args: ["install", "x"] },
      deps,
    );
    expect(bad.type).toBe("error");
  });

  it("subagents lists children and loads one by id", async () => {
    const deps = makeDeps(makeSession());
    const listed = await executeHostCommand(
      { name: "subagents", args: [], sessionId: "session-1" },
      deps,
    );
    expect(listed.type === "message" && listed.text).toContain("Explore");
    await expect(
      executeHostCommand(
        { name: "subagents", args: ["child-1"], sessionId: "session-1" },
        deps,
      ),
    ).resolves.toEqual({
      type: "sessionOp",
      op: "load",
      sessionId: "child-1",
    });
  });

  it("jobs prints running work and export writes through the host", async () => {
    const deps = makeDeps(makeSession());
    const none = await executeHostCommand({ name: "jobs", args: [] }, deps);
    expect(none.type === "message" && none.text).toContain(
      "No background work",
    );
    const exported = await executeHostCommand(
      { name: "export", args: ["markdown"], sessionId: "session-1" },
      deps,
    );
    expect(exported.type === "message" && exported.text).toContain(
      "/tmp/export.md",
    );
    const badFormat = await executeHostCommand(
      { name: "export", args: ["pdf"], sessionId: "session-1" },
      deps,
    );
    expect(badFormat.type).toBe("error");
  });

  it("plugins install is trust-gated behind a confirm argument", async () => {
    const deps = makeDeps(makeSession());
    const preview = await executeHostCommand(
      { name: "plugins", args: ["install", "beta@official"] },
      deps,
    );
    expect(preview.type === "message" && preview.text).toContain(
      "github: acme/beta",
    );
    expect(preview.type === "message" && preview.text).toContain(
      "/plugins install beta@official confirm",
    );
    const installed = await executeHostCommand(
      { name: "plugins", args: ["install", "beta@official", "confirm"] },
      deps,
    );
    expect(installed.type === "message" && installed.text).toContain(
      "Installed beta@official",
    );
    const search = await executeHostCommand(
      { name: "plugins", args: ["search", "beta"] },
      deps,
    );
    expect(search.type === "message" && search.text).toContain("beta@official");
    const badSub = await executeHostCommand(
      { name: "plugins", args: ["frobnicate"] },
      deps,
    );
    expect(badSub.type).toBe("error");
  });

  it("mcp subcommands run the same executor with the trust gate", async () => {
    const deps = makeDeps(makeSession());
    const preview = await executeHostCommand(
      { name: "mcp", args: ["install", "github"] },
      deps,
    );
    expect(preview.type === "message" && preview.text).toContain(
      "npx -y server-github",
    );
    expect(preview.type === "message" && preview.text).toContain(
      "/mcp install github confirm",
    );
    const disabled = await executeHostCommand(
      { name: "mcp", args: ["disable", "filesystem"] },
      deps,
    );
    expect(disabled.type === "message" && disabled.text).toContain(
      "Disabled MCP server filesystem",
    );
    const badSub = await executeHostCommand(
      { name: "mcp", args: ["frobnicate"] },
      deps,
    );
    expect(badSub.type).toBe("error");
  });

  it("context asks the pane to open the usage panel", async () => {
    await expect(
      executeHostCommand(
        { name: "context", args: [] },
        makeDeps(makeSession()),
      ),
    ).resolves.toEqual({
      type: "hostAction",
      action: { kind: "openContextPanel" },
    });
  });

  it("context <tokens> writes the global context window", async () => {
    const result = await executeHostCommand(
      { name: "context", args: ["400000"], sessionId: "session-1" },
      makeDeps(makeSession()),
    );
    expect(result.type).toBe("message");
    if (result.type === "message") {
      expect(result.text).toContain("context.contextWindow");
      expect(result.text).toContain("400000");
    }
  });

  it("permissions lists, edits rules and switches mode", async () => {
    const deps = makeDeps(makeSession());
    const listed = await executeHostCommand(
      { name: "permissions", args: [] },
      deps,
    );
    expect(listed.type === "message" && listed.text).toContain("Read");
    await executeHostCommand(
      { name: "permissions", args: ["add", "deny", "Bash(rm:*)"] },
      deps,
    );
    const after = await executeHostCommand(
      { name: "permissions", args: ["list"] },
      deps,
    );
    expect(after.type === "message" && after.text).toContain("Bash(rm:*)");
    const removed = await executeHostCommand(
      { name: "permissions", args: ["remove", "deny", "Bash(rm:*)"] },
      deps,
    );
    expect(removed.type).toBe("message");
    await expect(
      executeHostCommand({ name: "permissions", args: ["mode", "plan"] }, deps),
    ).resolves.toEqual({
      type: "stateChange",
      change: { kind: "permissionMode", mode: "plan" },
    });
    const badMode = await executeHostCommand(
      { name: "permissions", args: ["mode", "yolo"] },
      deps,
    );
    expect(badMode.type).toBe("error");
  });

  it("config gets, sets and unsets known keys only", async () => {
    const deps = makeDeps(makeSession());
    const got = await executeHostCommand(
      { name: "config", args: ["get", "locale"] },
      deps,
    );
    expect(got.type === "message" && got.text).toContain("en");
    await executeHostCommand(
      { name: "config", args: ["set", "defaultMode", "auto"] },
      deps,
    );
    const after = await executeHostCommand(
      { name: "config", args: ["defaultMode"] },
      deps,
    );
    expect(after.type === "message" && after.text).toContain("auto");
    const unset = await executeHostCommand(
      { name: "config", args: ["unset", "defaultMode"] },
      deps,
    );
    expect(unset.type).toBe("message");
    const unknown = await executeHostCommand(
      { name: "config", args: ["get", "nope"] },
      deps,
    );
    expect(unknown.type).toBe("error");
  });

  it("memory lists, opens existing files and toggles", async () => {
    const deps = makeDeps(makeSession());
    const listed = await executeHostCommand({ name: "memory", args: [] }, deps);
    expect(listed.type === "message" && listed.text).toContain("TNT.md");
    await expect(
      executeHostCommand({ name: "memory", args: ["open", "global"] }, deps),
    ).resolves.toEqual({
      type: "hostAction",
      action: { kind: "openFile", path: "/home/user/.tnt/TNT.md" },
    });
    const missing = await executeHostCommand(
      { name: "memory", args: ["open", "project"] },
      deps,
    );
    expect(missing.type).toBe("error");
    const off = await executeHostCommand(
      { name: "memory", args: ["disable"] },
      deps,
    );
    expect(off.type === "message" && off.text).toContain("disabled");
  });

  it("hooks, skills and agents list and toggle", async () => {
    const deps = makeDeps(makeSession());
    const hooks = await executeHostCommand({ name: "hooks", args: [] }, deps);
    expect(hooks.type === "message" && hooks.text).toContain("PreToolUse");
    const hookOff = await executeHostCommand(
      { name: "hooks", args: ["disable", "1"] },
      deps,
    );
    expect(hookOff.type === "message" && hookOff.text).toContain(
      "Disabled hook 1",
    );
    const hookBad = await executeHostCommand(
      { name: "hooks", args: ["disable", "9"] },
      deps,
    );
    expect(hookBad.type).toBe("error");

    const skills = await executeHostCommand({ name: "skills", args: [] }, deps);
    expect(skills.type === "message" && skills.text).toContain("review");
    const skillOff = await executeHostCommand(
      { name: "skills", args: ["disable", "review"] },
      deps,
    );
    expect(skillOff.type === "message" && skillOff.text).toContain(
      "Disabled skill review",
    );

    const agents = await executeHostCommand({ name: "agents", args: [] }, deps);
    expect(agents.type === "message" && agents.text).toContain("Explore");
    const agentOff = await executeHostCommand(
      { name: "agents", args: ["disable", "Explore"] },
      deps,
    );
    expect(agentOff.type === "message" && agentOff.text).toContain(
      "Disabled agent Explore",
    );
    const badSub = await executeHostCommand(
      { name: "agents", args: ["frobnicate"] },
      deps,
    );
    expect(badSub.type).toBe("error");
  });

  it("title/goal on a never-saved session error without creating it", async () => {
    const session = makeSession();
    const deps = makeDeps(session);
    deps.sessionExists = () => false;

    const title = await executeHostCommand(
      { name: "title", args: ["New"], sessionId: "session-1" },
      deps,
    );
    expect(title.type).toBe("error");
    const goal = await executeHostCommand(
      { name: "goal", args: ["Ship"], sessionId: "session-1" },
      deps,
    );
    expect(goal.type).toBe("error");
    expect(deps.saved).toHaveLength(0);
    expect(session.title).toBe("Old title");
    expect(session.goal).toBeUndefined();

    // Read-only forms explain locally instead of materialising a shell.
    const shown = await executeHostCommand(
      { name: "title", args: [], sessionId: "session-1" },
      deps,
    );
    expect(shown.type).toBe("message");
    expect(deps.saved).toHaveLength(0);
  });

  it("compact refuses while another compaction is in flight", async () => {
    const session = makeSession({
      history: [
        { message: { role: "user", content: "hi" } },
        { message: { role: "assistant", content: "hello" } },
      ] as Session["history"],
    });
    const deps = { ...makeDeps(session), isCompacting: () => true };
    const refused = await executeHostCommand(
      { name: "compact", args: [], sessionId: "session-1" },
      deps,
    );
    expect(refused.type).toBe("error");
    if (refused.type === "error") {
      expect(refused.message).toContain("already in progress");
    }
    expect(session.history).toHaveLength(2);
  });

  it("selectSessionModel prefers the session's own model", () => {
    const models = [{ title: "A" }, { title: "B" }];
    expect(selectSessionModel(models, "B", models[0])?.title).toBe("B");
    // Session model no longer configured: fall back to the selected one.
    expect(selectSessionModel(models, "Gone", models[0])?.title).toBe("A");
    expect(selectSessionModel(models, undefined, models[1])?.title).toBe("B");
    expect(selectSessionModel(models, null, undefined)).toBeUndefined();
  });

  it("markdown export annotates omitted tool/system entries", () => {
    const session = makeSession({
      history: [
        { message: { role: "system", content: "sys" } },
        { message: { role: "user", content: "hi" } },
        {
          message: { role: "assistant", content: "working" },
          toolCallStates: [{ toolCallId: "t1" }, { toolCallId: "t2" }],
        },
        { message: { role: "tool", content: "result" } },
      ] as Session["history"],
    });
    const md = sessionToMarkdown(session);
    expect(md).toContain("hi");
    expect(md).toContain("working");
    // The count is a lower bound, and the note must say so.
    expect(md).toContain(
      "at least 4 tool/system/non-text entries were omitted",
    );
    expect(md).toContain("/export json");

    // Attached context items are omitted too, so they are counted:
    // an export whose only omission is context must still say so.
    const withContext = sessionToMarkdown(
      makeSession({
        history: [
          {
            message: { role: "user", content: "see attached" },
            contextItems: [{ name: "a.ts" }, { name: "b.ts" }],
          },
        ] as Session["history"],
      }),
    );
    expect(withContext).toContain("see attached");
    expect(withContext).toContain(
      "at least 2 tool/system/non-text entries were omitted",
    );

    const clean = sessionToMarkdown(
      makeSession({
        history: [
          { message: { role: "user", content: "hi" } },
        ] as Session["history"],
      }),
    );
    expect(clean).not.toContain("omitted");
  });

  it("todos says when the Todo tool is not offered on this surface", async () => {
    const deps = makeDeps(makeSession());
    deps.toolNames = ["Read", "Write"];
    const result = await executeHostCommand(
      { name: "todos", args: [], sessionId: "session-1" },
      deps,
    );
    expect(result.type === "message" && result.text).toContain(
      "Todo tool is not offered",
    );

    const withTool = makeDeps(makeSession());
    withTool.toolNames = ["Todo"];
    const empty = await executeHostCommand(
      { name: "todos", args: [], sessionId: "session-1" },
      withTool,
    );
    expect(empty.type === "message" && empty.text).toContain(
      "No todos in this session yet",
    );
  });
});
