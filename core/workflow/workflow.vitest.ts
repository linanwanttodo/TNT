import * as fs from "node:fs";
import * as os from "node:os";
import * as path from "node:path";

import { describe, expect, it } from "vitest";

import { validateAgainstSchema } from "./schema";
import {
  createJsonlLedger,
  parseWorkflowMeta,
  readWorkflowLedger,
  runWorkflow,
} from "./index";
import type {
  WorkflowAgentOutcome,
  WorkflowAgentRequest,
  WorkflowDispatch,
  WorkflowEvent,
} from "./index";

const delay = (ms: number) =>
  new Promise<void>((resolve) => setTimeout(resolve, ms));

function echoDispatch(
  impl?: (
    req: WorkflowAgentRequest,
    signal: AbortSignal,
  ) => Promise<WorkflowAgentOutcome> | WorkflowAgentOutcome,
): { dispatch: WorkflowDispatch; requests: WorkflowAgentRequest[] } {
  const requests: WorkflowAgentRequest[] = [];
  const dispatch: WorkflowDispatch = async (req, signal) => {
    requests.push(req);
    if (impl) {
      return impl(req, signal);
    }
    return {
      text: `done:${req.prompt}`,
      usage: { promptTokens: 10, completionTokens: 5, costUsd: 0.01 },
    };
  };
  return { dispatch, requests };
}

describe("runWorkflow basics", () => {
  it("runs agent() + return, with args, phase, log, events and usage", async () => {
    const { dispatch, requests } = echoDispatch();
    const events: WorkflowEvent[] = [];
    const result = await runWorkflow({
      script: `
        phase("Explore");
        log("starting " + args.topic);
        const a = await agent("look at " + args.topic, { label: "scout", agentType: "explore" });
        phase("Synthesize");
        const b = await agent("summarize: " + a);
        return { a, b, spent: budget.spentUsd(), remaining: budget.remainingUsd() };
      `,
      args: { topic: "auth" },
      limits: { budgetUsd: 1 },
      dispatch,
      onEvent: (e) => events.push(e),
    });

    expect(result.status).toBe("completed");
    expect(result.result).toEqual({
      a: "done:look at auth",
      b: "done:summarize: done:look at auth",
      spent: 0.02,
      remaining: 0.98,
    });
    expect(result.agentsStarted).toBe(2);
    expect(result.usage).toEqual({
      promptTokens: 20,
      completionTokens: 10,
      costUsd: 0.02,
    });
    expect(result.phases).toEqual(["Explore", "Synthesize"]);
    expect(result.logs).toEqual(["starting auth"]);
    expect(requests[0]).toMatchObject({
      prompt: "look at auth",
      label: "scout",
      agentType: "explore",
      phase: "Explore",
      attempt: 1,
    });
    expect(requests[1].phase).toBe("Synthesize");
    expect(events.map((e) => e.type)).toEqual([
      "run_started",
      "phase",
      "log",
      "agent_started",
      "agent_finished",
      "phase",
      "agent_started",
      "agent_finished",
      "run_finished",
    ]);
    const started = events.find((e) => e.type === "agent_started");
    expect(started).toMatchObject({ label: "scout", phase: "Explore" });
  });

  it("fails when the script throws, keeping partial usage", async () => {
    const { dispatch } = echoDispatch();
    const result = await runWorkflow({
      script: `await agent("x"); throw new Error("boom");`,
      dispatch,
    });
    expect(result.status).toBe("failed");
    expect(result.error).toContain("boom");
    expect(result.agentsStarted).toBe(1);
    expect(result.usage.costUsd).toBeCloseTo(0.01);
  });

  it("rejects a non-serializable return value", async () => {
    const { dispatch } = echoDispatch();
    const result = await runWorkflow({
      script: `return { fn: () => 1 };`,
      dispatch,
    });
    expect(result.status).toBe("failed");
    expect(result.error).toContain("not serializable");
  });

  it("exposes no host globals in the sandbox", async () => {
    const { dispatch } = echoDispatch();
    const result = await runWorkflow({
      script: `return [typeof console, typeof fetch, typeof setTimeout].join(",");`,
      dispatch,
    });
    // setTimeout is caught by the static scan; check console/fetch only.
    expect(result.status).toBe("failed");
    const ok = await runWorkflow({
      script: `return [typeof console, typeof fetch].join(",");`,
      dispatch,
    });
    expect(ok.status).toBe("completed");
    expect(ok.result).toBe("undefined,undefined");
  });
});

describe("parallel / pipeline", () => {
  it("parallel respects the concurrency cap", async () => {
    let inFlight = 0;
    let maxInFlight = 0;
    const { dispatch } = echoDispatch(async (req) => {
      inFlight++;
      maxInFlight = Math.max(maxInFlight, inFlight);
      await delay(15);
      inFlight--;
      return { text: req.prompt };
    });
    const result = await runWorkflow({
      script: `
        const thunks = [];
        for (let i = 0; i < 10; i++) thunks.push(() => agent("job-" + i));
        return await parallel(thunks);
      `,
      limits: { concurrency: 3 },
      dispatch,
    });
    expect(result.status).toBe("completed");
    expect(result.result).toEqual(
      Array.from({ length: 10 }, (_, i) => `job-${i}`),
    );
    expect(maxInFlight).toBe(3);
    expect(result.agentsStarted).toBe(10);
  });

  it("parallel turns item failures into null and logs them", async () => {
    const { dispatch } = echoDispatch((req) => {
      if (req.prompt === "bad") {
        throw new Error("nope");
      }
      return { text: req.prompt };
    });
    const result = await runWorkflow({
      script: `return await parallel([() => agent("ok"), () => agent("bad"), () => agent("ok2")]);`,
      dispatch,
    });
    expect(result.status).toBe("completed");
    expect(result.result).toEqual(["ok", null, "ok2"]);
    expect(result.logs.some((l) => l.includes("parallel item 1"))).toBe(true);
  });

  it("parallel rejects non-function items before dispatching", async () => {
    const { dispatch, requests } = echoDispatch();
    const result = await runWorkflow({
      script: `return await parallel([() => agent("x"), "nope"]);`,
      dispatch,
    });
    expect(result.status).toBe("failed");
    expect(result.error).toContain("must be a function");
    expect(requests).toHaveLength(0);
  });

  it("pipeline has no barrier between stages", async () => {
    const order: string[] = [];
    const { dispatch } = echoDispatch(async (req) => {
      order.push(`start:${req.prompt}`);
      await delay(req.prompt === "s1-slow" ? 60 : 5);
      order.push(`end:${req.prompt}`);
      return { text: req.prompt };
    });
    const result = await runWorkflow({
      script: `
        return await pipeline(
          ["slow", "fast"],
          (prev, item) => agent("s1-" + item),
          (prev, item, index) => agent("s2-" + item + "-" + index),
        );
      `,
      dispatch,
    });
    expect(result.status).toBe("completed");
    expect(result.result).toEqual(["s2-slow-0", "s2-fast-1"]);
    // fast item reaches stage 2 before slow item finishes stage 1.
    expect(order.indexOf("start:s2-fast-1")).toBeLessThan(
      order.indexOf("end:s1-slow"),
    );
  });

  it("pipeline failure yields null for that item and skips later stages", async () => {
    const { dispatch, requests } = echoDispatch((req) => {
      if (req.prompt === "s1-bad") {
        throw new Error("stage failed");
      }
      return { text: req.prompt };
    });
    const result = await runWorkflow({
      script: `
        return await pipeline(
          ["good", "bad"],
          (prev, item) => agent("s1-" + item),
          (prev, item) => agent("s2-" + item),
        );
      `,
      dispatch,
    });
    expect(result.status).toBe("completed");
    expect(result.result).toEqual(["s2-good", null]);
    expect(requests.map((r) => r.prompt)).not.toContain("s2-bad");
  });
});

describe("limits and budget", () => {
  it("maxAgents throws into the script and can be caught", async () => {
    const { dispatch, requests } = echoDispatch();
    const result = await runWorkflow({
      script: `
        await agent("a");
        await agent("b");
        try {
          await agent("c");
          return "not-thrown";
        } catch (e) {
          return "caught:" + e.name;
        }
      `,
      limits: { maxAgents: 2 },
      dispatch,
    });
    expect(result.status).toBe("completed");
    expect(result.result).toBe("caught:WorkflowLimitError");
    expect(requests).toHaveLength(2);
    expect(result.agentsStarted).toBe(2);
  });

  it("uncaught maxAgents overflow fails the run, keeping started count", async () => {
    const { dispatch } = echoDispatch();
    const result = await runWorkflow({
      script: `await parallel([() => agent("a"), () => agent("b"), () => agent("c")]); return "done";`,
      limits: { maxAgents: 2 },
      dispatch,
    });
    // parallel converts the overflow to null, so the run still completes.
    expect(result.status).toBe("completed");
    expect(result.agentsStarted).toBe(2);

    const serial = await runWorkflow({
      script: `await agent("a"); await agent("b"); await agent("c"); return "done";`,
      limits: { maxAgents: 2 },
      dispatch,
    });
    expect(serial.status).toBe("failed");
    expect(serial.error).toContain("maxAgents=2");
    expect(serial.agentsStarted).toBe(2);
  });

  it("budget cap aborts in-flight agents and blocks later agent() calls", async () => {
    let slowSignal: AbortSignal | undefined;
    const { dispatch, requests } = echoDispatch(async (req, signal) => {
      if (req.prompt === "slow") {
        slowSignal = signal;
        await new Promise<void>((_resolve, reject) => {
          signal.addEventListener(
            "abort",
            () => reject(new Error("aborted by signal")),
            { once: true },
          );
        });
        return { text: "slow done" };
      }
      return { text: req.prompt, usage: { costUsd: 1.2 } };
    });
    const result = await runWorkflow({
      script: `
        const batch = await parallel([() => agent("pricey"), () => agent("slow")]);
        let later;
        try {
          await agent("later");
          later = "dispatched";
        } catch (e) {
          later = "blocked:" + e.name;
        }
        return { batch, later, spent: budget.spentUsd() };
      `,
      limits: { budgetUsd: 1, concurrency: 2 },
      dispatch,
    });
    expect(result.status).toBe("completed");
    expect(result.result).toEqual({
      batch: ["pricey", null],
      later: "blocked:WorkflowBudgetError",
      spent: 1.2,
    });
    // The reservation gate holds "slow" back until "pricey" reports;
    // once the cap is crossed it is never dispatched at all.
    expect(slowSignal).toBeUndefined();
    expect(requests.map((r) => r.prompt)).toEqual(["pricey"]);
  });

  it("does not serialize agents when the provider reports zero cost", async () => {
    let active = 0;
    let peak = 0;
    const { dispatch } = echoDispatch(async (req) => {
      active += 1;
      peak = Math.max(peak, active);
      await delay(40);
      active -= 1;
      return {
        text: req.prompt,
        usage: { promptTokens: 0, completionTokens: 0, costUsd: 0 },
      };
    });
    const result = await runWorkflow({
      script: `
        const out = await parallel([() => agent("a"), () => agent("b"), () => agent("c")]);
        return out.join(",");
      `,
      limits: { budgetUsd: 1, concurrency: 3 },
      dispatch,
    });
    expect(result.status).toBe("completed");
    expect(peak).toBeGreaterThan(1);
  });

  it("token budget caps later agents", async () => {
    const { dispatch, requests } = echoDispatch(() => ({
      text: "x",
      usage: { promptTokens: 60, completionTokens: 50 },
    }));
    const result = await runWorkflow({
      script: `
        await agent("a");
        try { await agent("b"); return "not-blocked"; }
        catch (e) { return "blocked:" + budget.spentTokens() + "/" + budget.totalTokens; }
      `,
      limits: { budgetTokens: 100 },
      dispatch,
    });
    expect(result.status).toBe("completed");
    expect(result.result).toBe("blocked:110/100");
    expect(requests).toHaveLength(1);
  });
});

describe("cancellation and confirmation", () => {
  it("cancel aborts in-flight dispatch, queued agents never start", async () => {
    const controller = new AbortController();
    const { dispatch, requests } = echoDispatch(async (req, signal) => {
      if (req.prompt === "first") {
        controller.abort();
        await new Promise<void>((_resolve, reject) => {
          signal.addEventListener("abort", () => reject(new Error("aborted")), {
            once: true,
          });
        });
      }
      return { text: req.prompt, usage: { costUsd: 0.5 } };
    });
    const result = await runWorkflow({
      script: `return await parallel([() => agent("first"), () => agent("second")]);`,
      limits: { concurrency: 1 },
      signal: controller.signal,
      dispatch,
    });
    expect(result.status).toBe("cancelled");
    expect(result.result).toBeUndefined();
    expect(result.error).toContain("cancelled");
    expect(requests.map((r) => r.prompt)).toEqual(["first"]);
    expect(result.agentsStarted).toBe(1);
  });

  it("cancelled status wins even if the script catches and returns", async () => {
    const controller = new AbortController();
    const { dispatch } = echoDispatch(async (_req, signal) => {
      controller.abort();
      if (signal.aborted) {
        throw Object.assign(new Error("aborted"), {
          usage: { costUsd: 0.75 },
        });
      }
      await new Promise<void>((_resolve, reject) => {
        signal.addEventListener("abort", () => reject(new Error("aborted")), {
          once: true,
        });
      });
      return { text: "never" };
    });
    const result = await runWorkflow({
      script: `
        try { await agent("x"); } catch (e) { /* swallow */ }
        return "recovered";
      `,
      signal: controller.signal,
      dispatch,
    });
    expect(result.status).toBe("cancelled");
    expect(result.result).toBeUndefined();
  });

  it("confirm rejection means zero dispatches and status rejected", async () => {
    const { dispatch, requests } = echoDispatch();
    let planSeen: unknown;
    const result = await runWorkflow({
      script: `export const meta = { name: "demo", phases: ["A"] };\nreturn await agent("x");`,
      limits: { concurrency: 4, budgetUsd: 2 },
      dispatch,
      confirm: async (plan) => {
        planSeen = plan;
        return false;
      },
    });
    expect(result.status).toBe("rejected");
    expect(requests).toHaveLength(0);
    expect(result.agentsStarted).toBe(0);
    expect(planSeen).toMatchObject({
      meta: { name: "demo", phases: ["A"] },
      limits: { concurrency: 4, maxAgents: 200, budgetUsd: 2 },
    });
    expect((planSeen as { scriptPreview: string }).scriptPreview).toContain(
      "agent",
    );
  });

  it("confirm approval runs the script; preview is truncated", async () => {
    const { dispatch } = echoDispatch();
    let preview = "";
    const result = await runWorkflow({
      script: `// ${"x".repeat(3000)}\nreturn await agent("hi");`,
      dispatch,
      confirm: async (plan) => {
        preview = plan.scriptPreview;
        return true;
      },
    });
    expect(result.status).toBe("completed");
    expect(result.result).toBe("done:hi");
    expect(preview.length).toBeLessThan(2100);
    expect(preview).toContain("[truncated]");
  });
});

describe("sandbox escapes", () => {
  const escapes: [string, string][] = [
    ["require", `const fs = require("fs"); return 1;`],
    ["process", `return process.cwd();`],
    ["dynamic import", `const m = await import("fs"); return 1;`],
    ["eval", `return eval("1+1");`],
    ["Function", `return Function("return 1")();`],
    ["globalThis", `return globalThis;`],
    ["constructor chain", `return agent.constructor("return 1")();`],
    ["bracket constructor", `return agent["constructor"]("return 1")();`],
    ["setTimeout", `setTimeout(() => {}, 1); return 1;`],
  ];
  for (const [name, script] of escapes) {
    it(`rejects ${name} before any dispatch`, async () => {
      const { dispatch, requests } = echoDispatch();
      const result = await runWorkflow({ script, dispatch });
      expect(result.status).toBe("failed");
      expect(result.error).toContain("rejected");
      expect(requests).toHaveLength(0);
    });
  }

  it("proto-chain escape via string concatenation cannot compile code", async () => {
    const { dispatch } = echoDispatch(() => ({
      text: "{}",
      structured: { a: 1 },
    }));
    // Bypasses the static scan; must still fail because injected globals
    // and cloned results are sandbox-realm and code generation is off.
    const viaAgent = await runWorkflow({
      script: `
        const F = Object.getPrototypeOf(agent)["con" + "structor"];
        return F("return 1")();
      `,
      dispatch,
    });
    expect(viaAgent.status).toBe("failed");

    const viaResult = await runWorkflow({
      script: `
        const r = await agent("x", { schema: { type: "object" } });
        const F = Object.getPrototypeOf(r)["con" + "structor"]["con" + "structor"];
        return F("return this.process")();
      `,
      dispatch,
    });
    expect(viaResult.status).toBe("failed");
  });

  it("does not false-positive on prose in strings and comments", async () => {
    const { dispatch } = echoDispatch();
    const result = await runWorkflow({
      script: `
        // process the require() calls carefully
        const note = "eval Function globalThis process.";
        return await agent("explain " + note);
      `,
      dispatch,
    });
    expect(result.status).toBe("completed");
  });
});

describe("schema and retries", () => {
  const schema = {
    type: "object",
    required: ["verdict", "score"],
    properties: {
      verdict: { type: "string", enum: ["pass", "fail"] },
      score: { type: "number" },
      tags: { type: "array", items: { type: "string" } },
    },
    additionalProperties: false,
  };

  it("parses JSON from text and returns the structured object", async () => {
    const { dispatch } = echoDispatch(() => ({
      text: 'Here you go:\n```json\n{"verdict":"pass","score":9,"tags":["a"]}\n```',
    }));
    const result = await runWorkflow({
      script: `return await agent("judge", { schema: ${JSON.stringify(schema)} });`,
      dispatch,
    });
    expect(result.status).toBe("completed");
    expect(result.result).toEqual({ verdict: "pass", score: 9, tags: ["a"] });
  });

  it("prefers outcome.structured over text", async () => {
    const { dispatch } = echoDispatch(() => ({
      text: "not json at all",
      structured: { verdict: "fail", score: 1 },
    }));
    const result = await runWorkflow({
      script: `return await agent("judge", { schema: ${JSON.stringify(schema)} });`,
      dispatch,
    });
    expect(result.status).toBe("completed");
    expect(result.result).toEqual({ verdict: "fail", score: 1 });
  });

  it("schema failure is retryable; attempt increments", async () => {
    const { dispatch, requests } = echoDispatch((req) =>
      req.attempt === 1
        ? { text: '{"verdict":"maybe","score":3}' }
        : { text: '{"verdict":"pass","score":3}' },
    );
    const result = await runWorkflow({
      script: `return await agent("judge", { schema: ${JSON.stringify(schema)}, retries: 2 });`,
      dispatch,
    });
    expect(result.status).toBe("completed");
    expect(result.result).toEqual({ verdict: "pass", score: 3 });
    expect(requests.map((r) => r.attempt)).toEqual([1, 2]);
  });

  it("schema failure after retries throws to the script", async () => {
    const { dispatch } = echoDispatch(() => ({
      text: '{"verdict":"pass"}',
    }));
    const events: WorkflowEvent[] = [];
    const result = await runWorkflow({
      script: `
        try {
          await agent("judge", { schema: ${JSON.stringify(schema)}, retries: 1 });
          return "not-thrown";
        } catch (e) {
          return "caught";
        }
      `,
      dispatch,
      onEvent: (e) => events.push(e),
    });
    expect(result.status).toBe("completed");
    expect(result.result).toBe("caught");
    const failed = events.find((e) => e.type === "agent_failed");
    expect(failed).toMatchObject({
      error: expect.stringContaining("missing required property"),
    });
  });

  it("retries dispatch failures and clamps retries to 3", async () => {
    let calls = 0;
    const { dispatch, requests } = echoDispatch(() => {
      calls++;
      if (calls < 3) {
        throw new Error(`flaky ${calls}`);
      }
      return { text: "finally" };
    });
    const result = await runWorkflow({
      script: `return await agent("x", { retries: 99 });`,
      dispatch,
    });
    expect(result.status).toBe("completed");
    expect(result.result).toBe("finally");
    expect(requests.map((r) => r.attempt)).toEqual([1, 2, 3]);
    expect(result.agentsStarted).toBe(1);
  });

  it("gives up after retries are exhausted", async () => {
    const { dispatch, requests } = echoDispatch(() => {
      throw new Error("always down");
    });
    const result = await runWorkflow({
      script: `return await agent("x", { retries: 2 });`,
      dispatch,
    });
    expect(result.status).toBe("failed");
    expect(result.error).toContain("always down");
    expect(requests).toHaveLength(3);
  });
});

describe("meta parsing", () => {
  it("parses multiline meta with single quotes and trailing commas", () => {
    const meta = parseWorkflowMeta(`
      export const meta = {
        name: 'audit',
        description: "check things",
        phases: ['Scan', 'Report',],
      };
      return 1;
    `);
    expect(meta).toEqual({
      name: "audit",
      description: "check things",
      phases: ["Scan", "Report"],
    });
  });

  it("returns undefined for absent or non-literal meta", () => {
    expect(parseWorkflowMeta(`return 1;`)).toBeUndefined();
    expect(
      parseWorkflowMeta(`export const meta = { name: someVar };`),
    ).toBeUndefined();
    expect(
      parseWorkflowMeta(`export const meta = { description: "no name" };`),
    ).toBeUndefined();
    expect(
      parseWorkflowMeta("export const meta = { name: `x-${1}` };"),
    ).toBeUndefined();
  });

  it("strips meta before execution and reports it on run_started", async () => {
    const { dispatch } = echoDispatch();
    const events: WorkflowEvent[] = [];
    const result = await runWorkflow({
      script: `
        export const meta = { name: "demo", phases: ["A", "B"] };
        phase("A");
        return await agent("x");
      `,
      dispatch,
      onEvent: (e) => events.push(e),
    });
    expect(result.status).toBe("completed");
    expect(events[0]).toMatchObject({
      type: "run_started",
      meta: { name: "demo", phases: ["A", "B"] },
    });
  });

  it("opts.meta overrides script meta", async () => {
    const { dispatch } = echoDispatch();
    const events: WorkflowEvent[] = [];
    await runWorkflow({
      script: `export const meta = { name: "script" }; return 1;`,
      meta: { name: "host" },
      dispatch,
      onEvent: (e) => events.push(e),
    });
    expect(events[0]).toMatchObject({ meta: { name: "host" } });
  });
});

describe("ledger", () => {
  it("JSONL round-trip tolerates corrupt lines", async () => {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-workflow-"));
    const file = path.join(dir, "nested", "run.jsonl");
    const { dispatch } = echoDispatch();
    const result = await runWorkflow({
      script: `phase("A"); log("hi"); return await agent("x");`,
      dispatch,
      ledger: createJsonlLedger(file),
      runId: "run-123",
    });
    expect(result.status).toBe("completed");

    fs.appendFileSync(file, "not json{\n\n");
    const events = readWorkflowLedger(file);
    expect(events.map((e) => e.type)).toEqual([
      "run_started",
      "phase",
      "log",
      "agent_started",
      "agent_finished",
      "run_finished",
    ]);
    expect(events.every((e) => e.runId === "run-123")).toBe(true);
    expect(readWorkflowLedger(path.join(dir, "missing.jsonl"))).toEqual([]);
    fs.rmSync(dir, { recursive: true, force: true });
  });

  it("ledger and onEvent failures do not affect the run", async () => {
    const { dispatch } = echoDispatch();
    const result = await runWorkflow({
      script: `return await agent("x");`,
      dispatch,
      ledger: {
        append: () => {
          throw new Error("disk full");
        },
      },
      onEvent: () => {
        throw new Error("ui exploded");
      },
    });
    expect(result.status).toBe("completed");
    expect(result.result).toBe("done:x");
  });
});

describe("worker isolation (script cannot freeze the host)", () => {
  it("terminates a synchronous infinite loop after await agent()", async () => {
    const { dispatch } = echoDispatch();
    let hostTimerFired = false;
    setTimeout(() => {
      hostTimerFired = true;
    }, 50);
    const started = Date.now();
    const result = await runWorkflow({
      script: `await agent("x"); while (true) {}`,
      dispatch,
      syncTimeoutMs: 500,
    });
    expect(result.status).toBe("failed");
    expect(result.error).toContain("terminated");
    expect(result.agentsStarted).toBe(1);
    // The host event loop kept turning while the script spun.
    expect(hostTimerFired).toBe(true);
    expect(Date.now() - started).toBeLessThan(5000);
  });

  it("cancellation terminates a dead-looping script", async () => {
    const controller = new AbortController();
    const { dispatch } = echoDispatch(async (req) => {
      setTimeout(() => controller.abort(), 50);
      return { text: req.prompt };
    });
    let hostTimerFired = false;
    setTimeout(() => {
      hostTimerFired = true;
    }, 20);
    const started = Date.now();
    const result = await runWorkflow({
      script: `await agent("x"); while (true) {}`,
      dispatch,
      signal: controller.signal,
      // Long sync timeout: only cancellation can stop this quickly.
      syncTimeoutMs: 60_000,
    });
    expect(result.status).toBe("cancelled");
    expect(hostTimerFired).toBe(true);
    expect(Date.now() - started).toBeLessThan(5000);
  });

  it("a getter trap in the return value hangs only the worker", async () => {
    const { dispatch } = echoDispatch();
    let hostTimerFired = false;
    setTimeout(() => {
      hostTimerFired = true;
    }, 50);
    const result = await runWorkflow({
      script: `
        const evil = {};
        Object.defineProperty(evil, "x", { enumerable: true, get() { while (true) {} } });
        return evil;
      `,
      dispatch,
      syncTimeoutMs: 500,
    });
    expect(result.status).toBe("failed");
    expect(result.error).toContain("terminated");
    expect(hostTimerFired).toBe(true);
  });

  it("a getter trap in agent opts hangs only the worker", async () => {
    const { dispatch, requests } = echoDispatch();
    const result = await runWorkflow({
      script: `
        const opts = {};
        Object.defineProperty(opts, "label", { enumerable: true, get() { while (true) {} } });
        return await agent("x", opts);
      `,
      dispatch,
      syncTimeoutMs: 500,
    });
    expect(result.status).toBe("failed");
    expect(result.error).toContain("terminated");
    expect(requests).toHaveLength(0);
  });

  it("wall-clock timeout terminates the script and aborts dispatch", async () => {
    let dispatchSignal: AbortSignal | undefined;
    const { dispatch } = echoDispatch(async (_req, signal) => {
      dispatchSignal = signal;
      await delay(5000);
      return { text: "too late" };
    });
    const started = Date.now();
    const result = await runWorkflow({
      script: `return await agent("slow");`,
      dispatch,
      wallTimeoutMs: 150,
    });
    expect(result.status).toBe("failed");
    expect(result.error).toContain("wall-clock");
    expect(dispatchSignal?.aborted).toBe(true);
    expect(Date.now() - started).toBeLessThan(5000);
  });

  it("caps retained logs", async () => {
    const { dispatch } = echoDispatch();
    const result = await runWorkflow({
      script: `for (let i = 0; i < 1500; i++) log("line " + i); return "done";`,
      dispatch,
    });
    expect(result.status).toBe("completed");
    expect(result.logs.length).toBeLessThanOrEqual(1001);
    expect(result.logs.some((l) => l.includes("truncated"))).toBe(true);
  });
});

describe("budget accounting for failed agents", () => {
  const failingWithUsage = (costUsd: number) => () => {
    throw Object.assign(new Error("agent exploded"), {
      usage: { promptTokens: 40, completionTokens: 10, costUsd },
    });
  };

  it("books failure usage and blocks later agent() calls past the cap", async () => {
    const { dispatch, requests } = echoDispatch(failingWithUsage(1.2));
    const events: WorkflowEvent[] = [];
    const result = await runWorkflow({
      script: `
        try { await agent("a"); } catch (e) { /* original error */ }
        try { await agent("b"); return "dispatched"; }
        catch (e) { return "blocked:" + e.name + ":" + budget.spentUsd(); }
      `,
      limits: { budgetUsd: 1 },
      dispatch,
      onEvent: (e) => events.push(e),
    });
    expect(result.status).toBe("completed");
    expect(result.result).toBe("blocked:WorkflowBudgetError:1.2");
    expect(result.usage.costUsd).toBeCloseTo(1.2);
    expect(result.usage.promptTokens).toBe(40);
    expect(requests).toHaveLength(1);
    const failed = events.find((e) => e.type === "agent_failed");
    expect(failed).toMatchObject({ usage: { costUsd: 1.2 } });
  });

  it("does not dispatch a retry after failure usage crosses the cap", async () => {
    const { dispatch, requests } = echoDispatch(failingWithUsage(1.2));
    const result = await runWorkflow({
      script: `
        try { await agent("a", { retries: 2 }); return "not-thrown"; }
        catch (e) { return "caught:" + e.name; }
      `,
      limits: { budgetUsd: 1 },
      dispatch,
    });
    expect(result.result).toBe("caught:WorkflowBudgetError");
    expect(requests).toHaveLength(1);
  });

  it("queued agents never dispatch after a failure crosses the cap", async () => {
    const { dispatch, requests } = echoDispatch((req) => {
      if (req.prompt === "pricey-fail") {
        return failingWithUsage(1.2)();
      }
      return { text: req.prompt };
    });
    const result = await runWorkflow({
      script: `return await parallel([() => agent("pricey-fail"), () => agent("queued")]);`,
      limits: { budgetUsd: 1, concurrency: 1 },
      dispatch,
    });
    expect(result.status).toBe("completed");
    expect(result.result).toEqual([null, null]);
    expect(requests.map((r) => r.prompt)).toEqual(["pricey-fail"]);
    expect(result.usage.costUsd).toBeCloseTo(1.2);
  });

  it("an in-flight agent ignoring the budget abort does not return its result", async () => {
    const { dispatch } = echoDispatch(async (req) => {
      if (req.prompt === "stubborn") {
        await delay(40);
        return { text: "stubborn done", usage: { costUsd: 0.5 } };
      }
      return { text: req.prompt, usage: { costUsd: 1.2 } };
    });
    const result = await runWorkflow({
      script: `return await parallel([() => agent("pricey"), () => agent("stubborn")]);`,
      limits: { budgetUsd: 1, concurrency: 2 },
      dispatch,
    });
    expect(result.status).toBe("completed");
    expect(result.result).toEqual(["pricey", null]);
    // The reservation gate never dispatched "stubborn" alongside
    // "pricey", so only the pricey spend exists to book.
    expect(result.usage.costUsd).toBeCloseTo(1.2);
  });
});

describe("budget reservation and script settle", () => {
  it("concurrent agents cannot multiply overspend past the cap", async () => {
    const { dispatch, requests } = echoDispatch(async (req) => {
      await delay(10);
      return { text: req.prompt, usage: { costUsd: 1 } };
    });
    const result = await runWorkflow({
      script: `return await parallel(${JSON.stringify(
        Array.from({ length: 8 }, (_, i) => i),
      )}.map((i) => () => agent("a" + i)));`,
      limits: { budgetUsd: 0.1, concurrency: 8 },
      dispatch,
    });
    expect(result.status).toBe("completed");
    // Only the first agent is dispatched; the rest wait on the
    // reservation gate and are blocked once the cap is crossed.
    expect(requests).toHaveLength(1);
    expect(result.usage.costUsd).toBeCloseTo(1);
    expect(result.result).toEqual([
      "a0",
      null,
      null,
      null,
      null,
      null,
      null,
      null,
    ]);
  });

  it("aborts and books usage of a dispatch the script never awaited", async () => {
    let seenSignal: AbortSignal | undefined;
    const { dispatch } = echoDispatch(async (_req, signal) => {
      seenSignal = signal;
      await new Promise<void>((_resolve, reject) => {
        signal.addEventListener(
          "abort",
          () =>
            reject(
              Object.assign(new Error("aborted"), {
                usage: { promptTokens: 10, completionTokens: 5, costUsd: 0.5 },
              }),
            ),
          { once: true },
        );
      });
      return { text: "never" };
    });
    const result = await runWorkflow({
      script: `agent("background"); return "done";`,
      dispatch,
    });
    expect(result.status).toBe("completed");
    expect(result.result).toBe("done");
    expect(seenSignal?.aborted).toBe(true);
    expect(result.usage.costUsd).toBeCloseTo(0.5);
    expect(result.usage.promptTokens).toBe(10);
  });

  it("aborts unawaited dispatches when the script throws", async () => {
    let seenSignal: AbortSignal | undefined;
    const { dispatch } = echoDispatch(async (_req, signal) => {
      seenSignal = signal;
      await new Promise<void>((_resolve, reject) => {
        signal.addEventListener(
          "abort",
          () =>
            reject(
              Object.assign(new Error("aborted"), {
                usage: { costUsd: 0.25 },
              }),
            ),
          { once: true },
        );
      });
      return { text: "never" };
    });
    const result = await runWorkflow({
      script: `agent("background"); throw new Error("script boom");`,
      dispatch,
    });
    expect(result.status).toBe("failed");
    expect(result.error).toContain("script boom");
    expect(seenSignal?.aborted).toBe(true);
    expect(result.usage.costUsd).toBeCloseTo(0.25);
  });

  it("books in-flight usage before finalizing a cancellation", async () => {
    const controller = new AbortController();
    const { dispatch } = echoDispatch(async (_req, signal) => {
      controller.abort();
      if (signal.aborted) {
        throw Object.assign(new Error("aborted"), {
          usage: { costUsd: 0.75 },
        });
      }
      await new Promise<void>((_resolve, reject) => {
        signal.addEventListener(
          "abort",
          () =>
            reject(
              Object.assign(new Error("aborted"), {
                usage: { costUsd: 0.75 },
              }),
            ),
          { once: true },
        );
      });
      return { text: "never" };
    });
    const result = await runWorkflow({
      script: `return await agent("a");`,
      dispatch,
      signal: controller.signal,
    });
    expect(result.status).toBe("cancelled");
    expect(result.usage.costUsd).toBeCloseTo(0.75);
  });
});

describe("schema validation prototype safety", () => {
  it("does not treat inherited properties as present", () => {
    const schema = {
      type: "object",
      properties: {
        constructor: { type: "string" },
        toString: { type: "string" },
      },
      required: ["constructor", "toString"],
      additionalProperties: false,
    };
    const errors = validateAgainstSchema({}, schema);
    expect(errors).toContain('$: missing required property "constructor"');
    expect(errors).toContain('$: missing required property "toString"');
    // An own additional property named like a prototype member is
    // still reported, and a declared one validates normally.
    expect(
      validateAgainstSchema(
        { constructor: "x", toString: "y", hasOwnProperty: 1 },
        schema,
      ),
    ).toContain('$: additional property "hasOwnProperty" not allowed');
    expect(
      validateAgainstSchema({ constructor: "x", toString: "y" }, schema),
    ).toEqual([]);
  });
});

describe("agent progress reporting", () => {
  it("emits structural progress immediately, coalesces output, and carries detail on the final event", async () => {
    const events: WorkflowEvent[] = [];
    const ledgerEvents: (WorkflowEvent & { runId: string })[] = [];
    const dispatch: WorkflowDispatch = async (_req, _signal, report) => {
      report({
        model: "resolved-model",
        sessionId: "child-1",
        sessionOpenable: true,
      });
      report({ toolCall: { id: "t1", name: "Read", status: "running" } });
      report({ outputDelta: "hel" });
      report({ outputDelta: "lo" });
      report({ toolCall: { id: "t1", name: "Read", status: "completed" } });
      return {
        text: "hello",
        sessionId: "child-1",
        sessionOpenable: true,
        model: "resolved-model",
        usage: { promptTokens: 10, completionTokens: 5 },
      };
    };
    const result = await runWorkflow({
      script: `return await agent("go", { label: "scout" });`,
      dispatch,
      onEvent: (e) => events.push(e),
      ledger: {
        append: (e) => {
          ledgerEvents.push(e);
        },
      },
    });
    expect(result.status).toBe("completed");
    const progress = events.filter((e) => e.type === "agent_progress");
    // model/session, tool started, tool completed, one coalesced output
    // flush (before agent_finished, not after the 250ms timer).
    expect(progress).toHaveLength(4);
    expect(progress[0]).toMatchObject({
      model: "resolved-model",
      sessionId: "child-1",
      sessionOpenable: true,
    });
    expect(progress[3]).toMatchObject({ outputDelta: "hello" });
    const finished = events.find((e) => e.type === "agent_finished");
    expect(finished).toMatchObject({
      sessionId: "child-1",
      sessionOpenable: true,
      model: "resolved-model",
      toolCalls: [{ id: "t1", name: "Read", status: "completed" }],
    });
    // The ledger keeps structural progress but never output deltas.
    const ledgerProgress = ledgerEvents.filter(
      (e) => e.type === "agent_progress",
    );
    expect(ledgerProgress).toHaveLength(3);
    expect(
      ledgerProgress.every(
        (e) => e.type !== "agent_progress" || e.outputDelta === undefined,
      ),
    ).toBe(true);
  });

  it("carries detail attached to a rejection onto agent_failed", async () => {
    const events: WorkflowEvent[] = [];
    const dispatch: WorkflowDispatch = async (_req, _signal, report) => {
      report({ toolCall: { id: "t9", name: "Bash", status: "running" } });
      throw Object.assign(new Error("boom"), {
        usage: { promptTokens: 3, completionTokens: 1 },
        sessionId: "child-2",
        model: "m2",
        toolCalls: [{ id: "t9", name: "Bash", status: "failed" }],
      });
    };
    const result = await runWorkflow({
      script: `return await agent("go");`,
      dispatch,
      onEvent: (e) => events.push(e),
    });
    expect(result.status).toBe("failed");
    expect(events.find((e) => e.type === "agent_failed")).toMatchObject({
      sessionId: "child-2",
      model: "m2",
      toolCalls: [{ id: "t9", name: "Bash", status: "failed" }],
      usage: { promptTokens: 3, completionTokens: 1, costUsd: 0 },
    });
  });

  it("drops reports after the agent settles and sanitizes junk", async () => {
    const events: WorkflowEvent[] = [];
    let lateReport: ((p: never) => void) | undefined;
    const dispatch: WorkflowDispatch = async (_req, _signal, report) => {
      report({ model: "  " } as never);
      report({ toolCall: { id: "", name: "Read", status: "running" } });
      lateReport = report as (p: never) => void;
      return { text: "done" };
    };
    await runWorkflow({
      script: `return await agent("go");`,
      dispatch,
      onEvent: (e) => events.push(e),
    });
    lateReport?.({ model: "too-late" } as never);
    expect(events.filter((e) => e.type === "agent_progress")).toHaveLength(0);
    expect(events.find((e) => e.type === "agent_finished")).not.toMatchObject({
      model: expect.anything(),
    });
  });
});
