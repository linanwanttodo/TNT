import { describe, expect, it } from "vitest";

import { currentServices } from "../services/index.js";

import { engineServices } from "./context.js";
import { createRuntime } from "./runtime.js";

const tick = () => new Promise((resolve) => setTimeout(resolve, 1));

describe("SessionRuntime isolation", () => {
  it("keeps two interleaved runtimes on their own state", async () => {
    const alpha = createRuntime({
      sessionId: "session-alpha",
      cwd: "/workspace/alpha",
      model: "model-alpha",
      permissionMode: "plan",
    });
    const beta = createRuntime({
      sessionId: "session-beta",
      cwd: "/workspace/beta",
      model: "model-beta",
      permissionMode: "auto",
      isHeadless: true,
    });

    const runOne = (runtime: typeof alpha, text: string, delay: number) =>
      runtime.run(async () => {
        const engine = engineServices();
        const services = currentServices();
        engine.chatHistory.addUserMessage(text);
        await tick();
        engine.chatHistory.addAssistantMessage(`answer to ${text}`);
        await new Promise((resolve) => setTimeout(resolve, delay));
        return {
          history: engine.chatHistory.getHistory().map((item) => item.message),
          cacheKey: engine.session?.promptCacheKey(),
          cwd: runtime.cwd,
          model: engine.model.getState().model?.name,
          mode: engine.toolPermissions.getCurrentMode(),
          headless: engine.toolPermissions.isHeadless(),
          sameServices: services.chatHistory === engine.chatHistory,
          telemetry: runtime.telemetryTags,
          mcp: runtime.mcpServers,
          hooks: runtime.hookHandlers,
        };
      });

    const [first, second] = await Promise.all([
      runOne(alpha, "alpha question", 8),
      runOne(beta, "beta question", 1),
    ]);

    expect(first.history.map((message) => message.content)).toEqual([
      "alpha question",
      "answer to alpha question",
    ]);
    expect(second.history.map((message) => message.content)).toEqual([
      "beta question",
      "answer to beta question",
    ]);
    expect(first.cacheKey).toBe("tnt-session-alpha");
    expect(second.cacheKey).toBe("tnt-session-beta");
    expect(first.cacheKey).not.toBe(second.cacheKey);
    expect(first.cwd).toBe("/workspace/alpha");
    expect(second.cwd).toBe("/workspace/beta");
    expect(first.model).toBe("model-alpha");
    expect(second.model).toBe("model-beta");
    expect(first.mode).toBe("plan");
    expect(second.mode).toBe("auto");
    expect(first.headless).toBe(false);
    expect(second.headless).toBe(true);
    expect(first.sameServices).toBe(true);
    expect(second.sameServices).toBe(true);
    expect(first.mcp).not.toBe(second.mcp);
    expect(first.hooks).not.toBe(second.hooks);
    expect(first.telemetry["session.id"]).toBe("session-alpha");
    expect(second.telemetry["session.id"]).toBe("session-beta");
  });

  it("restores the outer runtime after a nested run finishes", async () => {
    const outer = createRuntime({
      sessionId: "outer",
      cwd: "/outer",
      model: "outer-model",
    });
    const inner = createRuntime({
      sessionId: "inner",
      cwd: "/inner",
      model: "inner-model",
    });

    await outer.run(async () => {
      engineServices().chatHistory.addUserMessage("outer before");
      await inner.run(async () => {
        engineServices().chatHistory.addUserMessage("inner only");
        await tick();
        expect(engineServices().session?.promptCacheKey()).toBe("tnt-inner");
      });
      expect(engineServices().session?.promptCacheKey()).toBe("tnt-outer");
      engineServices().chatHistory.addUserMessage("outer after");
    });

    expect(
      outer.chatHistory.getHistory().map((item) => item.message.content),
    ).toEqual(["outer before", "outer after"]);
    expect(
      inner.chatHistory.getHistory().map((item) => item.message.content),
    ).toEqual(["inner only"]);
  });

  it("replaces history only when the generation still matches", async () => {
    const runtime = createRuntime({ sessionId: "cas" });
    await runtime.run(async () => {
      const session = engineServices().session!;
      const generation = session.historyGeneration();
      expect(
        session.replaceHistoryIfGeneration(generation, [
          {
            message: { role: "user", content: "replaced" },
            contextItems: [],
          },
        ]),
      ).toBe(true);
      expect(session.replaceHistoryIfGeneration(generation, [])).toBe(false);
      expect(
        runtime.chatHistory.getHistory().map((item) => item.message.content),
      ).toEqual(["replaced"]);
    });
  });
});
