import * as fs from "node:fs";
import * as path from "node:path";

import { runCodeScript, type CodeModeResult } from "core/codemode/runner.js";
import { codebaseSearchTool } from "core/tools/codebaseSearch.js";
import { fetchTool } from "core/tools/fetch.js";
import { listFilesTool } from "core/tools/listFiles.js";
import { readFileTool } from "core/tools/readFile.js";
import type { Tool } from "core/tools/types.js";
import { viewDiffTool } from "core/tools/viewDiff.js";
import { env } from "core/util/env.js";
import { logger } from "core/util/log.js";
import {
  runInWorkspaceScope,
  workspaceRoot,
} from "core/util/workspaceScope.js";

import { loadSettings } from "../config/settings.js";
import { engineServices, runWithEngineServices } from "../engine/context.js";

import { astSearchTool } from "./astSearch.js";
import { checkBackgroundJobTool } from "./checkBackgroundJob.js";
import { diagnosticsTool } from "./diagnostics.js";
import { globFilesTool } from "./globFiles.js";
import { searchCodeTool } from "./searchCode.js";

/**
 * Code Mode read-only pilot: one `Code` tool whose script composes the
 * read-only tool set inside the workflow sandbox. Off by default
 * (`codeMode: true` in settings.json or TNT_CODE_MODE=1); when off the
 * tool is not advertised at all. Every tools.* call re-enters the normal
 * permission flow host-side, so policy/ask/deny semantics are identical
 * to calling the tool directly. Metrics append to
 * ~/.tnt/code-mode/metrics.jsonl for pilot evaluation.
 */

export const CODE_MODE_TOOLS: Tool[] = [
  readFileTool,
  listFilesTool,
  globFilesTool,
  searchCodeTool,
  astSearchTool,
  codebaseSearchTool,
  fetchTool,
  viewDiffTool,
  diagnosticsTool,
  checkBackgroundJobTool,
];

export function isCodeModeEnabled(): boolean {
  const fromEnv = process.env.TNT_CODE_MODE;
  if (fromEnv !== undefined) {
    return fromEnv === "1" || fromEnv.toLowerCase() === "true";
  }
  try {
    return loadSettings().codeMode === true;
  } catch {
    return false;
  }
}

function recordMetrics(result: CodeModeResult): void {
  try {
    const dir = path.join(env.continueHome, "code-mode");
    fs.mkdirSync(dir, { recursive: true });
    fs.appendFileSync(
      path.join(dir, "metrics.jsonl"),
      JSON.stringify({ at: new Date().toISOString(), ...result.metrics }) +
        "\n",
    );
  } catch (error) {
    logger.debug("code-mode metrics write failed", { error: String(error) });
  }
}

export const codeTool: Tool = {
  name: "Code",
  displayName: "Code",
  description: `Run a short JavaScript program that composes READ-ONLY tools with loops, branches and concurrency, returning only a compact synthesis. Use it when a task needs dependent steps over large intermediate results (search many files then read the few that match, glob then inspect each hit and aggregate) — intermediate results stay in script variables instead of entering your context. For a single lookup, call the tool directly; a script is more expensive there.

The script is an async function body (top-level await/return). No filesystem, network or shell access except through tools.*. Available, each returning text:
- tools.Read({filepath, startLine?, endLine?})
- tools.List({dirpath?})
- tools.Glob({pattern})
- tools.Search({pattern, path?})
- tools.AstSearch({pattern, language?})
- tools.CodebaseSearch({query})
- tools.Fetch({url})
- tools.Diff({path?})
- tools.Diagnostics({filepath?})
- tools.CheckBackgroundJob({job_id})
- parallel(thunks) runs () => tools.X(...) thunks concurrently; log(message) records progress for failure reports.

Write operations are not available in scripts. Each tools.* call goes through the normal permission policy; a denied call throws a catchable PermissionDenied error, and repeated denied calls cut the run off. At most 100 tool calls per script. Return a compact synthesis, not raw tool output.`,
  readonly: true,
  isBuiltIn: true,
  interruptible: "signal",
  parameters: {
    type: "object",
    required: ["script"],
    properties: {
      script: {
        type: "string",
        description:
          "Async function body using tools.* / parallel / log, returning a compact synthesis.",
      },
    },
  },
  run: async (args, context) => {
    const script = typeof args?.script === "string" ? args.script : "";
    if (!script.trim()) {
      throw new Error("Code requires a non-empty script");
    }
    const byName = new Map(CODE_MODE_TOOLS.map((t) => [t.name, t]));
    const { checkToolPermissionApproval } =
      await import("../stream/permissionFlow.js");
    const engine = engineServices();
    const isHeadless = engine.toolPermissions.isHeadless();
    const parentToolCallId = context?.toolCallId;
    // Inner calls ride the turn's event stream as child rows of this call,
    // so a surface can aggregate them under the script and expand the
    // detail. Results are capped: the full text is intermediate data the
    // script already consumed, not transcript material.
    const publish = engine.publishEvent;
    const publishChild = (
      event: Parameters<NonNullable<typeof publish>>[0],
    ) => {
      try {
        publish?.(event);
      } catch {
        // Reporting must never break the run it describes.
      }
    };
    // Only a surface that renders mid-run prompts (the IDE) gets ask
    // prompts for inner calls; elsewhere an "ask" stays fail-closed, as in
    // the CLI pilot.
    const callbacks =
      engine.interactivePermissions && publish
        ? {
            onToolPermissionRequest: (
              toolName: string,
              toolArgs: unknown,
              requestId: string,
              preview: unknown,
              details?: { toolCallId?: string; escalationReason?: string },
            ) =>
              publishChild({
                type: "permission.requested",
                requestId,
                toolCallId: details?.toolCallId,
                toolName,
                toolArgs,
                preview,
                escalationReason: details?.escalationReason,
                parentToolCallId,
              }),
            onToolPermissionResolved: (
              requestId: string,
              result: {
                approved: boolean;
                timedOut?: boolean;
                aborted?: boolean;
                decision?: string;
              },
            ) =>
              publishChild({
                type: "permission.resolved",
                requestId,
                approved: result.approved,
                decision: result.decision,
                timedOut: result.timedOut,
                aborted: result.aborted,
                parentToolCallId,
              }),
          }
        : undefined;
    let callIndex = 0;
    // The sandbox calls back from a worker message handler, outside the
    // async context that carries the workspace root; capture it here and
    // re-enter it per dispatch so relative paths resolve as they would for
    // a direct tool call.
    const root = workspaceRoot();

    try {
      const result = await runCodeScript(script, {
        tools: [...byName.keys()],
        signal: context?.signal,
        dispatch: (toolName, toolArgs, signal) =>
          runWithEngineServices(engine, () =>
            runInWorkspaceScope(root, async () => {
              const tool = byName.get(toolName)!;
              const call = {
                id: `${parentToolCallId ?? "code"}-${callIndex++}`,
                name: toolName,
                arguments: toolArgs,
                argumentsStr: JSON.stringify(toolArgs),
                startNotified: true,
                tool,
              };
              publishChild({
                type: "tool.started",
                toolCallId: call.id,
                toolName,
                args: toolArgs,
                parentToolCallId,
              });
              try {
                const approval = await checkToolPermissionApproval(
                  engine.toolPermissions.getState().permissions,
                  call as never,
                  callbacks as never,
                  isHeadless,
                  { signal },
                );
                if (!approval.approved) {
                  const error = new Error(
                    approval.message ??
                      `permission denied for ${toolName} (${approval.denialReason ?? "policy"})`,
                  );
                  error.name = "PermissionDenied";
                  throw error;
                }
                const effectiveArgs =
                  approval.updatedArguments === undefined
                    ? toolArgs
                    : (approval.updatedArguments as Record<string, unknown>);
                const output = await tool.run(effectiveArgs, {
                  toolCallId: call.id,
                  parallelToolCallCount: 1,
                  signal,
                });
                const text =
                  typeof output === "string" ? output : output.content;
                publishChild({
                  type: "tool.finished",
                  toolCallId: call.id,
                  toolName,
                  args: effectiveArgs,
                  status: "done",
                  result:
                    text.length > 2000
                      ? `${text.slice(0, 2000)}\n[truncated: ${text.length} chars total]`
                      : text,
                  parentToolCallId,
                });
                return text;
              } catch (error) {
                const denied =
                  error instanceof Error && error.name === "PermissionDenied";
                publishChild({
                  type: "tool.finished",
                  toolCallId: call.id,
                  toolName,
                  args: toolArgs,
                  status: denied ? "canceled" : "errored",
                  result:
                    error instanceof Error ? error.message : String(error),
                  parentToolCallId,
                });
                throw error;
              }
            }),
          ),
      });
      recordMetrics(result);
      const summary = `[Code: ${result.metrics.calls} calls, intermediate ${result.metrics.intermediateChars} chars, returned ${result.metrics.returnedChars} chars, filter ratio ${result.metrics.filterRatio}x, ${result.metrics.durationMs}ms]`;
      const body =
        typeof result.value === "string"
          ? result.value
          : JSON.stringify(result.value, null, 2);
      return `${body ?? ""}\n${summary}`;
    } catch (error) {
      const attached = (error as { codeMode?: CodeModeResult }).codeMode;
      if (attached) recordMetrics(attached);
      throw error;
    }
  },
};
