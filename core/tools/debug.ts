import type { ToolPolicy } from "@tnt/terminal-security";

import {
  formatBreakpoints,
  formatEvaluation,
  formatOutcome,
  formatScopes,
  formatSessionList,
  formatStackFrames,
  formatSummary,
  formatThreads,
  formatVariableNodes,
} from "../dap/format";
import { debugSessions } from "../dap/session";
import { resolveWithinWorkspace } from "../permissions/workspacePath";
import type { Tool, ToolRunContext } from "./types";
import { workspaceRoot } from "../util/workspaceScope";

export const DEBUG_ACTIONS = [
  "launch",
  "attach",
  "set_breakpoints",
  "clear_breakpoints",
  "continue",
  "step_over",
  "step_in",
  "step_out",
  "pause",
  "stack_trace",
  "scopes",
  "variables",
  "evaluate",
  "threads",
  "output",
  "sessions",
  "disconnect",
] as const;

export type DebugAction = (typeof DEBUG_ACTIONS)[number];

export interface DebugArgs {
  action: DebugAction;
  program?: string;
  args?: string[];
  cwd?: string;
  adapter?: string;
  stop_on_entry?: boolean;
  pid?: number;
  port?: number;
  host?: string;
  file?: string;
  lines?: number[];
  condition?: string;
  expression?: string;
  frame_id?: number;
  context?: string;
  variable_ref?: number;
  depth?: number;
  levels?: number;
  timeout?: number;
}

/**
 * Actions that start code or run it on demand. They always prompt, even when
 * the tool itself was allowed, because "inspect a paused program" and "run
 * this expression inside it" are different levels of trust.
 */
export const DEBUG_APPROVAL_ACTIONS: ReadonlySet<string> = new Set([
  "launch",
  "attach",
  "evaluate",
]);

const DEFAULT_TIMEOUT_SECONDS = 30;
const MAX_TIMEOUT_SECONDS = 120;

export function debugToolPolicy(
  base: ToolPolicy,
  parsedArgs: Record<string, unknown>,
): ToolPolicy {
  if (base === "disabled") return "disabled";
  const action = typeof parsedArgs.action === "string" ? parsedArgs.action : "";
  return DEBUG_APPROVAL_ACTIONS.has(action) ? "allowedWithPermission" : base;
}

interface CallContext {
  signal?: AbortSignal;
  timeout: number;
}

type ActionHandler = (
  args: DebugArgs,
  context: CallContext,
) => Promise<string>;

function timeoutMs(raw: unknown): number {
  const seconds =
    typeof raw === "number" && Number.isFinite(raw) && raw > 0
      ? Math.min(raw, MAX_TIMEOUT_SECONDS)
      : DEFAULT_TIMEOUT_SECONDS;
  return Math.round(seconds * 1000);
}

function workspacePath(raw: unknown, field: string): string {
  if (typeof raw !== "string" || raw.trim() === "") {
    throw new Error(`Debug ${field} is required.`);
  }
  const resolved = resolveWithinWorkspace(raw);
  if (!resolved) {
    throw new Error(`Debug ${field} must be inside the workspace: ${raw}`);
  }
  return resolved;
}

function optionalWorkspacePath(raw: unknown, field: string): string {
  return raw === undefined ? workspaceRoot() : workspacePath(raw, field);
}

function numberArg(raw: unknown, field: string): number {
  if (typeof raw !== "number" || !Number.isFinite(raw)) {
    throw new Error(`Debug ${field} must be a number.`);
  }
  return Math.round(raw);
}

function optionalNumber(raw: unknown, field: string): number | undefined {
  return raw === undefined ? undefined : numberArg(raw, field);
}

function linesArg(raw: unknown): number[] {
  const values = Array.isArray(raw) ? raw : raw === undefined ? [] : [raw];
  const lines = values
    .map((value) => Number(value))
    .filter((value) => Number.isInteger(value) && value > 0);
  if (lines.length === 0) {
    throw new Error("Debug lines must be a non-empty array of line numbers.");
  }
  return lines;
}

const launchProgram: ActionHandler = async (args, context) => {
  const program = workspacePath(args.program, "program");
  const cwd = optionalWorkspacePath(args.cwd, "cwd");
  const summary = await debugSessions().launch({
    program,
    cwd,
    ...(args.args ? { args: args.args } : {}),
    ...(args.adapter ? { adapter: args.adapter } : {}),
    ...(args.stop_on_entry ? { stopOnEntry: true } : {}),
    timeoutMs: context.timeout,
    signal: context.signal,
  });
  return formatSummary(summary);
};

const attachProgram: ActionHandler = async (args, context) => {
  const cwd = optionalWorkspacePath(args.cwd, "cwd");
  const pid = optionalNumber(args.pid, "pid");
  const port = optionalNumber(args.port, "port");
  const summary = await debugSessions().attach({
    cwd,
    ...(args.adapter ? { adapter: args.adapter } : {}),
    ...(pid === undefined ? {} : { pid }),
    ...(port === undefined ? {} : { port }),
    ...(args.host ? { host: args.host } : {}),
    timeoutMs: context.timeout,
    signal: context.signal,
  });
  return formatSummary(summary);
};

const setBreakpoints: ActionHandler = async (args) => {
  const file = workspacePath(args.file, "file");
  const breakpoints = await debugSessions().setBreakpoints(
    file,
    linesArg(args.lines),
    args.condition,
  );
  return formatBreakpoints(breakpoints, file);
};

const clearBreakpoints: ActionHandler = async (args) => {
  const file = args.file ? workspacePath(args.file, "file") : undefined;
  await debugSessions().clearBreakpoints(file);
  return file
    ? `Cleared breakpoints for ${file}.`
    : "Cleared all breakpoints.";
};

function stepHandler(action: string, verb: string): ActionHandler {
  return async (_args, context) => {
    const options = { timeoutMs: context.timeout, signal: context.signal };
    const manager = debugSessions();
    const outcome =
      action === "continue"
        ? await manager.continue(options)
        : await manager.step(
            action as "step_over" | "step_in" | "step_out",
            options,
          );
    return formatOutcome(outcome, verb, context.timeout);
  };
}

const pauseProgram: ActionHandler = async (_args, context) => {
  const summary = await debugSessions().pause({
    timeoutMs: context.timeout,
    signal: context.signal,
  });
  return formatSummary(summary);
};

const readStack: ActionHandler = async (args) => {
  const frames = await debugSessions().stackTrace(
    optionalNumber(args.levels, "levels"),
  );
  return formatStackFrames(frames);
};

const readScopes: ActionHandler = async (args) => {
  const scopes = await debugSessions().scopes(
    optionalNumber(args.frame_id, "frame_id"),
  );
  return formatScopes(scopes);
};

const readVariables: ActionHandler = async (args) => {
  const reference = args.variable_ref ?? args.frame_id;
  if (reference === undefined) {
    throw new Error(
      "Debug variables requires variable_ref (from scopes or a parent variable).",
    );
  }
  const nodes = await debugSessions().variables(
    numberArg(reference, "variable_ref"),
    optionalNumber(args.depth, "depth") ?? 1,
  );
  return `Variables:\n${formatVariableNodes(nodes)}`;
};

const evaluateExpression: ActionHandler = async (args) => {
  if (!args.expression) {
    throw new Error("Debug evaluate requires expression.");
  }
  const evaluation = await debugSessions().evaluate(
    args.expression,
    optionalNumber(args.frame_id, "frame_id"),
    args.context ?? "repl",
  );
  return formatEvaluation(evaluation);
};

const listThreads: ActionHandler = async () => {
  return formatThreads(await debugSessions().threads());
};

const readOutput: ActionHandler = async () => {
  const { output } = debugSessions().getOutput();
  return output.length > 0 ? output : "(no output captured)";
};

const listSessions: ActionHandler = async () => {
  return formatSessionList(debugSessions().listSessions());
};

const disconnect: ActionHandler = async () => {
  const summary = await debugSessions().terminate();
  return summary
    ? `${formatSummary(summary)}\nDebug session terminated.`
    : "No debug session to disconnect.";
};

const ACTION_HANDLERS: Record<DebugAction, ActionHandler> = {
  launch: launchProgram,
  attach: attachProgram,
  set_breakpoints: setBreakpoints,
  clear_breakpoints: clearBreakpoints,
  continue: stepHandler("continue", "Continue"),
  step_over: stepHandler("step_over", "Step over"),
  step_in: stepHandler("step_in", "Step in"),
  step_out: stepHandler("step_out", "Step out"),
  pause: pauseProgram,
  stack_trace: readStack,
  scopes: readScopes,
  variables: readVariables,
  evaluate: evaluateExpression,
  threads: listThreads,
  output: readOutput,
  sessions: listSessions,
  disconnect,
};

export async function runDebugAction(
  args: DebugArgs,
  context?: ToolRunContext,
): Promise<string> {
  const handler = ACTION_HANDLERS[args.action];
  if (!handler) {
    throw new Error(`Unsupported debug action: ${String(args.action)}`);
  }
  return handler(args, {
    signal: context?.signal,
    timeout: timeoutMs(args.timeout),
  });
}

export const debugTool: Tool = {
  name: "Debug",
  displayName: "Debug",
  description: `Drive a debug adapter (DAP): launch or attach a program, set breakpoints, step, and inspect stack frames, variables and expressions while it is paused.

Actions:
- launch {program, args?, cwd?, adapter?, stop_on_entry?} - start a program under a debug adapter (adapter picked by file extension)
- attach {adapter?, pid?|port?, host?, cwd?} - attach to a running process or an adapter listening on a port
- set_breakpoints {file, lines, condition?} - replace that file's breakpoints
- clear_breakpoints {file?} - clear one file or all breakpoints
- continue | step_over | step_in | step_out - resume or step; returns where the program stopped
- pause - interrupt a running program
- stack_trace {levels?} - frames of the stopped thread
- scopes {frame_id?} - variable scopes of a frame (top frame by default)
- variables {variable_ref, depth?} - variables of a scope or a reference from a previous call
- evaluate {expression, frame_id?, context?} - evaluate an expression in the debuggee
- threads, output, sessions - list threads, read captured program output, list sessions
- disconnect - end the session and terminate the debuggee

Breakpoints persist across a restart and are applied during launch, so set_breakpoints can be called before launch or while stopped. All paths must be inside the workspace.`,
  parameters: {
    type: "object",
    required: ["action"],
    properties: {
      action: {
        type: "string",
        description: "The debug operation to perform.",
        enum: [...DEBUG_ACTIONS],
      },
      program: {
        type: "string",
        description: "Program path to debug (workspace-relative or absolute).",
      },
      args: {
        type: "array",
        description: "Arguments passed to the program.",
        items: { type: "string" },
      },
      cwd: {
        type: "string",
        description:
          "Working directory for the program; defaults to the workspace root.",
      },
      adapter: {
        type: "string",
        description:
          "Adapter name: debugpy, dlv, gdb, lldb-dap, or one from .tnt/dap.json. Inferred from the program when omitted.",
      },
      stop_on_entry: {
        type: "boolean",
        description: "Pause at the first line of the program.",
      },
      pid: { type: "number", description: "Process id to attach to." },
      port: { type: "number", description: "Port to attach to." },
      host: { type: "string", description: "Host for a port attach." },
      file: {
        type: "string",
        description:
          "Source file for a breakpoint (workspace-relative or absolute).",
      },
      lines: {
        type: "array",
        description: "1-based line numbers for breakpoints in that file.",
        items: { type: "number" },
      },
      condition: {
        type: "string",
        description: "Optional breakpoint condition expression.",
      },
      expression: {
        type: "string",
        description: "Expression to evaluate in the debuggee.",
      },
      frame_id: {
        type: "number",
        description: "Stack frame id from stack_trace.",
      },
      context: {
        type: "string",
        description: "Evaluation context.",
        enum: ["repl", "watch", "hover", "variables"],
      },
      variable_ref: {
        type: "number",
        description:
          "Variables reference from scopes or a parent variable's [ref=N].",
      },
      depth: {
        type: "number",
        description: "Levels of nested variables to expand (default 1).",
      },
      levels: {
        type: "number",
        description: "Maximum stack frames to return (default 20).",
      },
      timeout: {
        type: "number",
        description:
          "Per-request timeout in seconds (default 30, max 120); continue/step report still-running on timeout instead of failing.",
      },
    },
  },
  readonly: false,
  isBuiltIn: true,
  interruptible: "signal",
  evaluateToolCallPolicy: debugToolPolicy,
  run: (args: DebugArgs, context?: ToolRunContext) =>
    runDebugAction(args, context),
};
