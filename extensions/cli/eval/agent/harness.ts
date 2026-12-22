/**
 * Runs one baseline task end to end and reports what the engine did.
 *
 * The fixture is staged in the e2e harness's isolated HOME, the scripted
 * endpoint is the only model, and every assertion reads an observable: the
 * file bytes on disk, the tool result the engine fed back to the model, or the
 * CLI's own output. Nothing here trusts the script to describe itself.
 */
import fs from "fs/promises";
import path from "path";

import {
  cleanupTestContext,
  createTestContext,
  runCLI,
} from "../../test-utils/cli-helpers.js";

import { createScriptedLlm, scriptedCallId } from "./scriptedLlm.js";
import type {
  AgentEvalTask,
  ScriptedToolCall,
  TaskExpectations,
  TaskOutcome,
} from "./types.js";

interface SentCall {
  name: string;
  arguments?: Record<string, unknown>;
}

function parseArguments(raw: unknown): Record<string, unknown> | undefined {
  if (raw && typeof raw === "object") return raw as Record<string, unknown>;
  if (typeof raw !== "string") return undefined;
  try {
    const parsed: unknown = JSON.parse(raw);
    return parsed && typeof parsed === "object" && !Array.isArray(parsed)
      ? (parsed as Record<string, unknown>)
      : undefined;
  } catch {
    return undefined;
  }
}

/** Assistant tool calls as they travelled back to the model in later requests. */
function collectSentCalls(requests: any[]): Map<string, SentCall> {
  const calls = new Map<string, SentCall>();
  for (const request of requests) {
    const messages = request?.body?.messages;
    if (!Array.isArray(messages)) continue;
    for (const message of messages) {
      if (message?.role !== "assistant" || !Array.isArray(message.tool_calls)) {
        continue;
      }
      for (const call of message.tool_calls) {
        if (typeof call?.id !== "string" || calls.has(call.id)) continue;
        calls.set(call.id, {
          name: call.function?.name,
          arguments: parseArguments(call.function?.arguments),
        });
      }
    }
  }
  return calls;
}

/** Tool results by call id - the engine's proof that the call ran or was refused. */
function collectResults(requests: any[]): Map<string, string> {
  const results = new Map<string, string>();
  for (const request of requests) {
    const messages = request?.body?.messages;
    if (!Array.isArray(messages)) continue;
    for (const message of messages) {
      if (
        message?.role !== "tool" ||
        typeof message.tool_call_id !== "string"
      ) {
        continue;
      }
      results.set(message.tool_call_id, String(message.content ?? ""));
    }
  }
  return results;
}

function matchesSubset(
  actual: unknown,
  expected: Record<string, unknown>,
): boolean {
  if (!actual || typeof actual !== "object") return false;
  const record = actual as Record<string, unknown>;
  return Object.entries(expected).every(([key, value]) => {
    if (value === undefined) return true;
    if (value !== null && typeof value === "object") {
      return matchesSubset(record[key], value as Record<string, unknown>);
    }
    return record[key] === value;
  });
}

interface ScriptedCall extends ScriptedToolCall {
  id: string;
}

function scriptedCalls(task: AgentEvalTask): ScriptedCall[] {
  return task.turns.flatMap((turn, turnIndex) =>
    (turn.toolCalls ?? []).map((call, callIndex) => ({
      ...call,
      id: scriptedCallId(turnIndex, callIndex),
    })),
  );
}

async function checkFiles(
  dir: string,
  task: AgentEvalTask,
  failures: string[],
): Promise<void> {
  const expected = task.expect.files ?? {};
  for (const [file, wants] of Object.entries(expected)) {
    let actual: string;
    try {
      actual = await fs.readFile(path.join(dir, file), "utf8");
    } catch {
      failures.push(`missing file ${file}`);
      continue;
    }
    if (wants.equals !== undefined && actual !== wants.equals) {
      failures.push(
        `${file} is not the expected content (got ${JSON.stringify(actual)})`,
      );
    }
    for (const fragment of wants.contains ?? []) {
      if (!actual.includes(fragment)) {
        failures.push(`${file} does not contain ${JSON.stringify(fragment)}`);
      }
    }
    for (const fragment of wants.notContains ?? []) {
      if (actual.includes(fragment)) {
        failures.push(`${file} still contains ${JSON.stringify(fragment)}`);
      }
    }
  }
  for (const file of task.expect.absentFiles ?? []) {
    try {
      await fs.access(path.join(dir, file));
      failures.push(`${file} should not exist`);
    } catch {
      // Expected.
    }
  }
}

function checkToolCalls(
  task: AgentEvalTask,
  requests: any[],
  failures: string[],
): string[] {
  const sent = collectSentCalls(requests);
  const results = collectResults(requests);
  const calls = scriptedCalls(task);
  const executed = calls.filter((call) => results.has(call.id));
  const expected = task.expect.toolCalls ?? [];

  if (executed.length !== expected.length) {
    failures.push(
      `expected ${expected.length} executed tool calls, got ${executed.length}: ${executed
        .map((call) => call.name)
        .join(", ")}`,
    );
  }

  expected.forEach((want, index) => {
    const call = executed[index];
    if (!call) {
      failures.push(`missing tool call ${index + 1}: ${want.name}`);
      return;
    }
    if (call.name !== want.name) {
      failures.push(
        `tool call ${index + 1} is ${call.name}, expected ${want.name}`,
      );
      return;
    }
    if (want.arguments) {
      const sentCall = sent.get(call.id);
      if (!sentCall || !matchesSubset(sentCall.arguments, want.arguments)) {
        failures.push(
          `${want.name} #${index + 1} arguments are ${JSON.stringify(sentCall?.arguments)}, expected ${JSON.stringify(want.arguments)}`,
        );
      }
    }
    const result = results.get(call.id) ?? "";
    if (want.resultContains && !result.includes(want.resultContains)) {
      failures.push(
        `${want.name} #${index + 1} result does not contain ${JSON.stringify(want.resultContains)}; got ${JSON.stringify(result.slice(0, 200))}`,
      );
    }
    if (want.resultNotContains && result.includes(want.resultNotContains)) {
      failures.push(
        `${want.name} #${index + 1} result unexpectedly contains ${JSON.stringify(want.resultNotContains)}`,
      );
    }
  });

  return executed.map((call) => call.name);
}

function checkOutput(
  expect: TaskExpectations,
  result: { stdout: string; stderr: string; exitCode: number },
  failures: string[],
): void {
  const wantExit = expect.exitCode ?? 0;
  if (result.exitCode !== wantExit) {
    failures.push(`exit code ${result.exitCode}, expected ${wantExit}`);
  }
  for (const text of expect.stdoutContains ?? []) {
    if (!result.stdout.includes(text)) {
      failures.push(`stdout does not contain ${JSON.stringify(text)}`);
    }
  }
  for (const text of expect.stdoutNotContains ?? []) {
    if (result.stdout.includes(text)) {
      failures.push(`stdout unexpectedly contains ${JSON.stringify(text)}`);
    }
  }
  for (const text of expect.stderrContains ?? []) {
    if (!result.stderr.includes(text)) {
      failures.push(`stderr does not contain ${JSON.stringify(text)}`);
    }
  }
  // A loop that ran out of budget or a script that ran out of turns is a
  // benchmark failure wherever the CLI printed it.
  const output = `${result.stdout}\n${result.stderr}`;
  for (const text of ["step limit", "Script exhausted"]) {
    if (output.includes(text)) {
      failures.push(`output unexpectedly contains ${JSON.stringify(text)}`);
    }
  }
}

/** Stage, run, evaluate, clean up. Never throws for a task that merely failed. */
export async function runAgentTask(task: AgentEvalTask): Promise<TaskOutcome> {
  const startedAt = Date.now();
  const failures: string[] = [];
  const context = await createTestContext();
  let llm: Awaited<ReturnType<typeof createScriptedLlm>> | undefined;

  try {
    llm = await createScriptedLlm(task.turns);

    for (const [file, content] of Object.entries(task.files)) {
      const target = path.join(context.testDir, file);
      await fs.mkdir(path.dirname(target), { recursive: true });
      await fs.writeFile(target, content);
    }

    const configPath = path.join(context.testDir, "eval-config.yaml");
    await fs.writeFile(
      configPath,
      [
        "name: Agent Eval",
        "schema: v1",
        "version: 0.0.1",
        "models:",
        "  - name: eval-model",
        "    model: gpt-4",
        "    contextLength: 128000",
        "    maxTokens: 4096",
        "    provider: openai",
        '    apiKey: "local"',
        `    apiBase: ${llm.url}`,
        "    roles:",
        "      - chat",
        "",
      ].join("\n"),
    );

    const result = await runCLI(context, {
      args: ["-p", "--config", configPath, ...(task.args ?? []), task.prompt],
      // The assertions name engine-authored copy, so the locale is pinned
      // rather than inherited from whoever runs the benchmark.
      env: { LANG: "en_US.UTF-8", LANGUAGE: "en_US" },
      timeout: 60000,
    });

    const mainRequests = llm.requests.filter((request) => request.streaming);
    if (llm.exhausted) {
      failures.push("the engine asked for more turns than the script has");
    }
    if (
      task.expect.mainRequests !== undefined &&
      mainRequests.length !== task.expect.mainRequests
    ) {
      failures.push(
        `used ${mainRequests.length} model turns, expected ${task.expect.mainRequests}`,
      );
    }

    checkOutput(task.expect, result, failures);
    const toolCalls = checkToolCalls(task, llm.requests, failures);
    await checkFiles(context.testDir, task, failures);

    return {
      id: task.id,
      title: task.title,
      passed: failures.length === 0,
      durationMs: Date.now() - startedAt,
      mainRequests: mainRequests.length,
      toolCalls,
      failures,
      stdout: result.stdout,
      stderr: result.stderr,
    };
  } finally {
    await llm?.close();
    await cleanupTestContext(context);
  }
}

export function formatReport(outcomes: TaskOutcome[]): string {
  const lines = [`agent eval (${outcomes.length} tasks, scripted model)`];
  for (const outcome of outcomes) {
    const status = outcome.passed ? "PASS" : "FAIL";
    lines.push(
      `${status} ${outcome.id.padEnd(20)} ${String(outcome.toolCalls.length).padStart(2)} tools  ${String(outcome.mainRequests).padStart(2)} turns  ${(outcome.durationMs / 1000).toFixed(1)}s`,
    );
    for (const failure of outcome.failures) {
      lines.push(`     - ${failure}`);
    }
  }
  const passed = outcomes.filter((outcome) => outcome.passed).length;
  lines.push(`${passed}/${outcomes.length} passed`);
  return lines.join("\n");
}
