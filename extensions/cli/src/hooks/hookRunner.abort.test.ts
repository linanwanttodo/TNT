import fs from "fs";
import os from "os";
import path from "path";

import type {
  HookHandler,
  HooksConfig,
  PreToolUseInput,
} from "core/hooks/types.js";
import { afterAll, afterEach, describe, expect, it, vi } from "vitest";

import { HookFixtures } from "../../test-utils/hookFixtures.js";

const captured = vi.hoisted(() => ({
  agentController: undefined as AbortController | undefined,
  promptSignal: undefined as AbortSignal | undefined,
}));

const sessionState = vi.hoisted(() => ({
  llmApi: { id: "session-api" },
  model: { name: "session-model", model: "gpt-x" },
  assistant: { models: [] },
  authConfig: null,
}));

vi.mock("../services/index.js", () => ({
  services: { model: { isReady: () => true, getState: () => sessionState } },
  serviceContainer: { get: async () => sessionState },
  SERVICE_NAMES: { MODEL: "model" },
}));

vi.mock("core/services/ModelService.js", () => ({
  ModelService: { findModelByName: () => null },
}));

// The delegated loop hangs until its controller aborts, the way a real run
// waiting on a provider does.
vi.mock("core/subagent/executor.js", () => ({
  executeSubAgent: vi.fn(
    ({ abortController }: { abortController: AbortController }) => {
      captured.agentController = abortController;
      return new Promise((resolve) => {
        abortController.signal.addEventListener(
          "abort",
          () => resolve({ success: false, response: "", error: "cancelled" }),
          { once: true },
        );
      });
    },
  ),
}));

// The prompt stream hangs until the signal it was handed aborts.
vi.mock("core/utils/exponentialBackoff.js", () => ({
  chatCompletionStreamWithBackoff: vi.fn(async () => ({
    async *[Symbol.asyncIterator]() {
      yield { choices: [{ delta: { content: "{}" } }] };
    },
  })),
  withExponentialBackoff: vi.fn(async function* (
    _factory: unknown,
    signal: AbortSignal,
  ): AsyncGenerator<unknown> {
    captured.promptSignal = signal;
    await new Promise((_, reject) => {
      signal.addEventListener("abort", () => reject(signal.reason), {
        once: true,
      });
    });
    yield undefined;
  }),
}));

vi.mock("core/util/log.js", () => ({
  logger: { debug: vi.fn(), info: vi.fn(), error: vi.fn(), warn: vi.fn() },
}));

import {
  DEFAULT_AGENT_TIMEOUT_SECONDS,
  runHooks,
} from "core/hooks/hookRunner.js";

const workDir = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-hooks-abort-"));
const fixtures = new HookFixtures(workDir);

afterAll(() => {
  fs.rmSync(workDir, {
    recursive: true,
    force: true,
    maxRetries: 40,
    retryDelay: 250,
  });
});

afterEach(() => {
  vi.unstubAllGlobals();
  captured.agentController = undefined;
  captured.promptSignal = undefined;
});

function input(): PreToolUseInput {
  return {
    hook_event_name: "PreToolUse",
    session_id: "sess-1",
    transcript_path: path.join(workDir, "transcript.jsonl"),
    cwd: workDir,
    tool_name: "Bash",
    tool_input: { command: "ls" },
    tool_use_id: "tool-1",
  };
}

function config(handler: HookHandler): HooksConfig {
  return { PreToolUse: [{ matcher: "*", hooks: [handler] }] };
}

function isAlive(pid: number): boolean {
  try {
    process.kill(pid, 0);
    return true;
  } catch {
    return false;
  }
}

async function waitFor(predicate: () => boolean): Promise<boolean> {
  for (let attempt = 0; attempt < 100; attempt++) {
    if (predicate()) return true;
    await new Promise((resolve) => setTimeout(resolve, 50));
  }
  return predicate();
}

describe("hook handlers honour the caller's abort signal", () => {
  it("kills a command hook's whole tree on abort instead of waiting out its timeout", async () => {
    const pidFile = path.join(workDir, "aborted-hook.pid");
    const controller = new AbortController();
    const running = runHooks(
      config({ type: "command", command: fixtures.spawnTree(pidFile) }),
      input(),
      workDir,
      undefined,
      controller.signal,
    );

    expect(await waitFor(() => fs.existsSync(pidFile))).toBe(true);
    const pid = Number(fs.readFileSync(pidFile, "utf-8"));
    controller.abort();

    const result = await running;
    expect(result.blocked).toBe(false);
    expect(result.results[0].exitCode).toBe(1);
    expect(result.results[0].stderr).toContain("aborted");
    expect(await waitFor(() => !isAlive(pid))).toBe(true);
  }, 30_000);

  it("aborts an in-flight http hook", async () => {
    let fetchSignal: AbortSignal | undefined;
    vi.stubGlobal(
      "fetch",
      vi.fn((_url: string, init: RequestInit) => {
        fetchSignal = init.signal ?? undefined;
        return new Promise((_resolve, reject) => {
          fetchSignal?.addEventListener(
            "abort",
            () => reject(fetchSignal?.reason),
            { once: true },
          );
        });
      }),
    );
    const controller = new AbortController();
    const running = runHooks(
      config({ type: "http", url: "http://127.0.0.1:9/hook" }),
      input(),
      workDir,
      undefined,
      controller.signal,
    );

    expect(await waitFor(() => fetchSignal !== undefined)).toBe(true);
    controller.abort();

    const result = await running;
    expect(result.blocked).toBe(false);
    expect(result.results[0].exitCode).toBe(1);
  });

  it("aborts a prompt hook's stream wait", async () => {
    const controller = new AbortController();
    const running = runHooks(
      config({ type: "prompt", prompt: "check $ARGUMENTS" }),
      input(),
      workDir,
      undefined,
      controller.signal,
    );

    expect(await waitFor(() => captured.promptSignal !== undefined)).toBe(true);
    controller.abort();

    const result = await running;
    expect(result.blocked).toBe(false);
    expect(result.results[0].exitCode).toBe(1);
  });

  it("aborts an agent hook's delegated run, with a 60s default timeout", async () => {
    expect(DEFAULT_AGENT_TIMEOUT_SECONDS).toBe(60);
    const controller = new AbortController();
    const running = runHooks(
      config({ type: "agent", prompt: "verify $ARGUMENTS" }),
      input(),
      workDir,
      undefined,
      controller.signal,
    );

    expect(await waitFor(() => captured.agentController !== undefined)).toBe(
      true,
    );
    expect(captured.agentController?.signal.aborted).toBe(false);
    controller.abort();

    const result = await running;
    expect(captured.agentController?.signal.aborted).toBe(true);
    expect(result.blocked).toBe(false);
    expect(result.results[0].exitCode).toBe(1);
  });

  it("runs nothing and spends no once handler when already aborted", async () => {
    const counter = path.join(workDir, "once-aborted-count");
    const onceKeys = new Set<string>();
    const controller = new AbortController();
    controller.abort();

    const result = await runHooks(
      config({
        type: "command",
        command: fixtures.bump(counter),
        once: true,
      }),
      input(),
      workDir,
      onceKeys,
      controller.signal,
    );

    expect(result).toEqual({ blocked: false, results: [] });
    expect(onceKeys.size).toBe(0);
    expect(fs.existsSync(counter)).toBe(false);
  });
});
