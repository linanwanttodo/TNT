import type { Session } from "core";
import { describe, expect, it } from "vitest";

import {
  executeHostCommand,
  listHostCommands,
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
    }),
    workspaceRoot: "/workspace",
    uiLanguage: "en",
    hostVersion: "1.95.0",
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
  it("returns the Phase 1 subset without CLI-only commands", () => {
    const names = listHostCommands().map((cmd) => cmd.name);
    expect(names.sort()).toEqual(
      [
        "clear",
        "cost",
        "goal",
        "help",
        "info",
        "init",
        "language",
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
    const model = await executeHostCommand({ name: "model", args: [] }, deps);
    expect(model.type).toBe("error");
    const compact = await executeHostCommand(
      { name: "compact", args: [] },
      deps,
    );
    expect(compact.type).toBe("error");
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
