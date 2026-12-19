import * as fs from "node:fs";
import * as path from "node:path";

import { runCodeScript, type CodeModeResult } from "core/codemode/runner.js";

import { loadSettings } from "../config/settings.js";
import { env } from "../config/env.js";
import { engineServices } from "../engine/context.js";
import { logger } from "../utils/logger.js";

import { astSearchTool } from "./astSearch.js";
import { checkBackgroundJobTool } from "./checkBackgroundJob.js";
import { codebaseSearchTool } from "./codebaseSearch.js";
import { diagnosticsTool } from "./diagnostics.js";
import { fetchTool } from "./fetch.js";
import { globFilesTool } from "./globFiles.js";
import { listFilesTool } from "./listFiles.js";
import { readFileTool } from "./readFile.js";
import { searchCodeTool } from "./searchCode.js";
import type { Tool } from "./types.js";
import { viewDiffTool } from "./viewDiff.js";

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
    const permissions = engine.toolPermissions.getState().permissions;
    const isHeadless = engine.toolPermissions.isHeadless();
    let callIndex = 0;

    try {
      const result = await runCodeScript(script, {
        tools: [...byName.keys()],
        signal: context?.signal,
        dispatch: async (toolName, toolArgs, signal) => {
          const tool = byName.get(toolName)!;
          const call = {
            id: `${context?.toolCallId ?? "code"}-${callIndex++}`,
            name: toolName,
            arguments: toolArgs,
            argumentsStr: JSON.stringify(toolArgs),
            startNotified: true,
            tool,
          };
          const approval = await checkToolPermissionApproval(
            permissions,
            call as never,
            undefined,
            isHeadless,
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
            approval.updatedArguments !== undefined
              ? (approval.updatedArguments as Record<string, unknown>)
              : toolArgs;
          const output = await tool.run(effectiveArgs, {
            toolCallId: call.id,
            parallelToolCallCount: 1,
            signal,
          });
          return typeof output === "string" ? output : output.content;
        },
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
