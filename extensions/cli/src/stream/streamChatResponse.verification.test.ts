import fs from "node:fs";
import os from "node:os";
import path from "node:path";

import { BaseLlmApi } from "@tnt/openai-adapters";
import type { ChatHistoryItem } from "core/index.js";
import type { ToolRunOutcome } from "core/tools/types.js";
import { convertToUnifiedHistory } from "core/util/messageConversion.js";
import { runInWorkspaceScope } from "core/util/workspaceScope.js";
import type { ChatCompletionChunk } from "openai/resources/chat/completions.mjs";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import type { TerminationReason } from "core/loop/termination.js";

import { streamChatResponse } from "core/stream/streamChatResponse.js";

const harness = vi.hoisted(() => ({
  rounds: [] as Array<{ outcomes?: any[] }>,
  cursor: 0,
}));

interface Outcome {
  name: string;
  succeeded: boolean;
  error?: unknown;
  details?: {
    arguments?: Record<string, unknown>;
    output?: string;
    outcome?: ToolRunOutcome;
  };
}

interface TestRound {
  chunks: ChatCompletionChunk[];
  outcomes?: Outcome[];
}

vi.mock("core/compaction/index.js", () => ({
  compactChatHistory: vi.fn(),
  pruneLastMessage: vi.fn((history) => history.slice(0, -1)),
  shouldAutoCompact: vi.fn(() => false),
  getAutoCompactMessage: vi.fn(() => "Auto-compacting..."),
}));

vi.mock("core/session/index.js", () => ({
  updateSessionHistory: vi.fn(),
  trackSessionUsage: vi.fn(),
  trackCompactionReduction: vi.fn(),
  noteUnreportedRequest: vi.fn(),
  getSessionFilePath: vi.fn(() => "/nonexistent/session.json"),
}));

vi.mock("core/utils/tokenizer.js", () => ({
  getModelMaxTokens: vi.fn(() => 70_000),
  getModelContextLimit: vi.fn(() => 200_000),
  countToolDefinitionTokens: vi.fn(() => 50),
  countChatHistoryItemTokens: vi.fn(() => 100),
  validateContextLength: vi.fn(() => ({ isValid: true })),
}));

vi.mock("core/telemetry/telemetryService.js", () => ({
  telemetryService: {
    logApiRequest: vi.fn(),
    recordResponseTime: vi.fn(),
    recordTokenUsage: vi.fn(),
    recordCost: vi.fn(),
  },
}));

vi.mock("core/util/log.js", () => ({
  logger: {
    info: vi.fn(),
    debug: vi.fn(),
    error: vi.fn(),
    warn: vi.fn(),
  },
}));

vi.mock("../services/index.js", () => ({
  services: {
    systemMessage: {
      getSystemMessage: vi.fn(() => Promise.resolve("System message")),
    },
    toolPermissions: {
      getState: vi.fn(() => ({ currentMode: "enabled" })),
      isHeadless: vi.fn(() => false),
    },
    chatHistory: {
      isReady: vi.fn(() => false),
      getHistory: vi.fn(() => []),
      setHistory: vi.fn(),
      addUserMessage: vi.fn(),
    },
  },
}));

vi.mock("core/stream/handleToolCalls.js", () => ({
  handleToolCalls: vi.fn(async (options: any) => {
    const round = harness.rounds[harness.cursor];
    harness.cursor += 1;
    for (const outcome of round?.outcomes ?? []) {
      options.onToolOutcome?.(
        outcome.name,
        outcome.succeeded,
        outcome.error,
        outcome.details,
      );
    }
    if (options.toolCalls.length === 0 && options.content) {
      options.chatHistory.push({
        message: { role: "assistant", content: options.content },
        contextItems: [],
      });
    }
    return false;
  }),
  getRequestTools: vi.fn(() => Promise.resolve([])),
}));

vi.mock("core/stream/streamChatResponse.compactionHelpers.js", () => ({
  handlePreApiCompaction: vi.fn((chatHistory) =>
    Promise.resolve({ chatHistory, wasCompacted: false }),
  ),
  handlePostToolValidation: vi.fn((_, chatHistory) =>
    Promise.resolve({ chatHistory, wasCompacted: false }),
  ),
  handleNormalAutoCompaction: vi.fn((chatHistory) =>
    Promise.resolve({ chatHistory, wasCompacted: false }),
  ),
}));

const mockModel = {
  provider: "openai",
  name: "gpt-4",
  model: "gpt-4",
  defaultCompletionOptions: { contextLength: 200_000, maxTokens: 4096 },
} as any;

let callCounter = 0;

function toolChunk(name: string): ChatCompletionChunk {
  callCounter += 1;
  return {
    id: "test",
    object: "chat.completion.chunk",
    created: Date.now(),
    model: "test-model",
    choices: [
      {
        index: 0,
        delta: {
          tool_calls: [
            {
              index: 0,
              id: `call_${callCounter}`,
              type: "function",
              function: { name, arguments: "{}" },
            },
          ],
        },
        finish_reason: null,
      },
    ],
  } as unknown as ChatCompletionChunk;
}

function textChunk(text: string): ChatCompletionChunk {
  return {
    id: "test",
    object: "chat.completion.chunk",
    created: Date.now(),
    model: "test-model",
    choices: [{ index: 0, delta: { content: text }, finish_reason: "stop" }],
  } as unknown as ChatCompletionChunk;
}

function editRound(filePath = "src/a.ts"): TestRound {
  return {
    chunks: [toolChunk("Edit")],
    outcomes: [
      {
        name: "Edit",
        succeeded: true,
        details: {
          arguments: { file_path: filePath },
          output: "Successfully edited",
        },
      },
    ],
  };
}

function bashRound(outcome: Omit<Outcome, "name">): TestRound {
  return {
    chunks: [toolChunk("Bash")],
    outcomes: [
      {
        name: "Bash",
        ...outcome,
        details: {
          arguments: { command: "npm test" },
          ...outcome.details,
        },
      },
    ],
  };
}

function answerRound(text: string): TestRound {
  return { chunks: [textChunk(text)] };
}

function scriptedApi(rounds: TestRound[]): BaseLlmApi {
  harness.rounds = rounds.map((round) => ({ outcomes: round.outcomes }));
  harness.cursor = 0;
  let call = 0;
  return {
    chatCompletionStream: vi.fn().mockImplementation(async function* () {
      const round = rounds[Math.min(call, rounds.length - 1)];
      call += 1;
      for (const chunk of round.chunks) {
        yield chunk;
      }
    }),
  } as unknown as BaseLlmApi;
}

function requests(llmApi: BaseLlmApi): any[] {
  return vi
    .mocked(llmApi.chatCompletionStream as any)
    .mock.calls.map((call: any[]) => call[0]);
}

const dirs: string[] = [];

function workspaceWithScripts(scripts?: Record<string, string>): string {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-verify-stream-"));
  dirs.push(dir);
  if (scripts) {
    fs.writeFileSync(
      path.join(dir, "package.json"),
      JSON.stringify({ scripts }),
    );
  }
  return dir;
}

async function run(
  dir: string,
  llmApi: BaseLlmApi,
  reasons: TerminationReason[],
  notices: Array<string | undefined> = [],
): Promise<string> {
  const history: ChatHistoryItem[] = convertToUnifiedHistory([
    { role: "user", content: "Edit the project" },
  ]);
  return runInWorkspaceScope(dir, () =>
    streamChatResponse(history, mockModel, llmApi, new AbortController(), {
      onTurnTerminated: (reason, detail) => {
        reasons.push(reason);
        notices.push(detail?.notice);
      },
    }),
  );
}

beforeEach(() => {
  vi.clearAllMocks();
  callCounter = 0;
});

afterEach(() => {
  for (const dir of dirs.splice(0)) {
    fs.rmSync(dir, { recursive: true, force: true });
  }
});

describe("streamChatResponse verification phase", () => {
  it("sends an edited turn back for its pending checks and accepts a pass", async () => {
    const dir = workspaceWithScripts({ test: "node check.mjs" });
    const llmApi = scriptedApi([
      editRound(),
      answerRound("Done."),
      bashRound({ succeeded: true, details: { output: "PASS" } }),
      answerRound("Verified."),
    ]);
    const reasons: TerminationReason[] = [];

    await run(dir, llmApi, reasons);

    expect(reasons).toEqual(["no_tool_calls"]);
    const sent = requests(llmApi);
    expect(sent).toHaveLength(4);
    expect(JSON.stringify(sent[1].messages)).not.toContain(
      "have not verified them",
    );
    expect(JSON.stringify(sent[2].messages)).toContain(
      "have not verified them",
    );
    expect(JSON.stringify(sent[2].messages)).toContain("npm run test");
  });

  it("feeds a failing check's output back and requires a passing rerun", async () => {
    const dir = workspaceWithScripts({ test: "node check.mjs" });
    const llmApi = scriptedApi([
      editRound(),
      bashRound({
        succeeded: true,
        details: { output: "Exit code 1\nFAIL: expected 2" },
      }),
      answerRound("It should pass."),
      bashRound({ succeeded: true, details: { output: "PASS" } }),
      answerRound("It passes now."),
    ]);
    const reasons: TerminationReason[] = [];

    await run(dir, llmApi, reasons);

    expect(reasons).toEqual(["no_tool_calls"]);
    const sent = requests(llmApi);
    expect(sent).toHaveLength(5);
    const failureRequest = JSON.stringify(sent[3].messages);
    expect(failureRequest).toContain("do not pass");
    expect(failureRequest).toContain("FAIL: expected 2");
  });

  it("fails a check whose command timed out", async () => {
    const dir = workspaceWithScripts({ test: "node check.mjs" });
    const llmApi = scriptedApi([
      editRound(),
      bashRound({
        succeeded: true,
        details: {
          output:
            "running\n\n[Command timed out after 180 seconds of no output.]",
          outcome: {
            status: "timeout",
            reason: "the command timed out before it reported a result",
          },
        },
      }),
      answerRound("It should pass."),
      bashRound({ succeeded: true, details: { output: "PASS" } }),
      answerRound("It passes now."),
    ]);
    const reasons: TerminationReason[] = [];

    await run(dir, llmApi, reasons);

    expect(reasons).toEqual(["no_tool_calls"]);
    const sent = requests(llmApi);
    expect(sent).toHaveLength(5);
    const failureRequest = JSON.stringify(sent[3].messages);
    expect(failureRequest).toContain("do not pass");
    expect(failureRequest).toContain(
      "the command timed out before it reported a result",
    );
  });

  it("ends as verification_failed after the retry budget is spent", async () => {
    const dir = workspaceWithScripts({ test: "node check.mjs" });
    const llmApi = scriptedApi([
      editRound(),
      answerRound("Done."),
      answerRound("Still done."),
      answerRound("Done again."),
    ]);
    const reasons: TerminationReason[] = [];
    const notices: Array<string | undefined> = [];

    await run(dir, llmApi, reasons, notices);

    expect(reasons).toEqual(["verification_failed"]);
    expect(requests(llmApi)).toHaveLength(4);
    expect(notices[0]).toContain("checks did not pass");
  });

  it("does nothing for a turn with edits in a project that declares no checks", async () => {
    const dir = workspaceWithScripts();
    const llmApi = scriptedApi([editRound(), answerRound("Done.")]);
    const reasons: TerminationReason[] = [];

    await run(dir, llmApi, reasons);

    expect(reasons).toEqual(["no_tool_calls"]);
    expect(requests(llmApi)).toHaveLength(2);
  });

  it("requires checks again after a passing check followed by another edit", async () => {
    const dir = workspaceWithScripts({ test: "node check.mjs" });
    const llmApi = scriptedApi([
      editRound(),
      bashRound({ succeeded: true, details: { output: "PASS" } }),
      editRound("src/b.ts"),
      answerRound("Done after the second edit."),
      bashRound({ succeeded: true, details: { output: "PASS" } }),
      answerRound("Verified."),
    ]);
    const reasons: TerminationReason[] = [];

    await run(dir, llmApi, reasons);

    expect(reasons).toEqual(["no_tool_calls"]);
    const sent = requests(llmApi);
    expect(sent).toHaveLength(6);
    expect(JSON.stringify(sent[4].messages)).toContain(
      "have not verified them",
    );
  });
});
