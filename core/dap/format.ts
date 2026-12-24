import type { DebugSessionManager } from "./session";
import type { DebugVariableNode } from "./session";
import type {
  DapEvaluateResponse,
  DapScope,
  DapStackFrame,
  DapThread,
  DebugBreakpoint,
  DebugContinueOutcome,
  DebugSessionSummary,
} from "./types";

export function formatLocation(summary: DebugSessionSummary): string | null {
  const location = summary.location;
  if (!location?.file) return null;
  const column = location.column !== undefined ? `:${location.column}` : "";
  const fn = location.functionName ? ` in ${location.functionName}` : "";
  return `${location.file}:${location.line ?? 0}${column}${fn}`;
}

export function formatSummary(summary: DebugSessionSummary): string {
  const lines = [`session ${summary.id}: ${summary.status}`];
  lines.push(`  adapter: ${summary.adapter}`);
  if (summary.program) lines.push(`  program: ${summary.program}`);
  lines.push(`  cwd: ${summary.cwd}`);
  const location = formatLocation(summary);
  if (location) lines.push(`  location: ${location}`);
  if (summary.stopReason) lines.push(`  reason: ${summary.stopReason}`);
  if (summary.exitCode !== undefined)
    lines.push(`  exit code: ${summary.exitCode}`);
  lines.push(`  ${formatBreakpointCounts(summary.breakpoints)}`);
  if (summary.outputBytes > 0)
    lines.push(`  output: ${summary.outputBytes} bytes`);
  return lines.join("\n");
}

export function formatBreakpointCounts(breakpoints: DebugBreakpoint[]): string {
  if (breakpoints.length === 0) return "breakpoints: none";
  const verified = breakpoints.filter((entry) => entry.verified).length;
  const pending = breakpoints.length - verified;
  const detail =
    pending > 0
      ? ` (${verified} verified, ${pending} pending)`
      : ` (${verified} verified)`;
  return `breakpoints: ${breakpoints.length}${detail}`;
}

export function formatBreakpoints(
  breakpoints: DebugBreakpoint[],
  file?: string,
): string {
  const header = file ? `Breakpoints for ${file}:` : "Breakpoints:";
  if (breakpoints.length === 0) return `${header}\n(none)`;
  const lines = breakpoints.map(
    (entry) =>
      `  line ${entry.line}: ${entry.verified ? "verified" : "pending"}` +
      (entry.condition ? ` if ${entry.condition}` : "") +
      (entry.message ? ` (${entry.message})` : ""),
  );
  return [header, ...lines].join("\n");
}

export function formatStackFrames(frames: DapStackFrame[]): string {
  if (frames.length === 0) return "Stack trace:\n(empty)";
  const lines = frames.map((frame) => {
    const file = frame.source?.path ?? "<unknown>";
    return `  #${frame.id} ${frame.name} @ ${file}:${frame.line}:${frame.column}`;
  });
  return ["Stack trace:", ...lines].join("\n");
}

export function formatScopes(scopes: DapScope[]): string {
  if (scopes.length === 0) return "Scopes:\n(none)";
  const lines = scopes.map(
    (scope) =>
      `  ${scope.name}: ref=${scope.variablesReference}${scope.expensive ? " (expensive)" : ""}`,
  );
  return ["Scopes:", ...lines].join("\n");
}

export function formatVariableNodes(
  nodes: DebugVariableNode[],
  indent = "",
): string {
  if (nodes.length === 0) return `${indent}(none)`;
  const lines: string[] = [];
  for (const node of nodes) {
    const type = node.type ? ` (${node.type})` : "";
    const ref = node.reference > 0 ? ` [ref=${node.reference}]` : "";
    lines.push(`${indent}${node.name} = ${node.value}${type}${ref}`);
    if (node.children && node.children.length > 0) {
      lines.push(formatVariableNodes(node.children, `${indent}  `));
    }
  }
  return lines.join("\n");
}

export function formatThreads(threads: DapThread[]): string {
  if (threads.length === 0) return "Threads:\n(none)";
  return ["Threads:", ...threads.map((t) => `  ${t.id}: ${t.name}`)].join("\n");
}

export function formatEvaluation(evaluation: DapEvaluateResponse): string {
  return `Result: ${evaluation.result}${evaluation.type ? ` (${evaluation.type})` : ""}`;
}

export function formatOutcome(
  outcome: DebugContinueOutcome,
  verb: string,
  timeoutMs: number,
): string {
  const lines: string[] = [];
  if (outcome.timedOut) {
    lines.push(
      `${verb}: still running after ${timeoutMs}ms (no stop event yet).`,
    );
  } else if (outcome.state === "stopped") {
    const location = formatLocation(outcome.summary);
    const reason = outcome.summary.stopReason
      ? ` (${outcome.summary.stopReason})`
      : "";
    lines.push(`${verb}: stopped${reason}${location ? ` at ${location}` : ""}`);
  } else if (outcome.state === "exited") {
    const code = outcome.summary.exitCode;
    lines.push(
      `${verb}: program exited${code !== undefined ? ` with code ${code}` : ""}`,
    );
  } else {
    lines.push(`${verb}: debug session terminated`);
  }
  return lines.join("\n");
}

export function formatSessionList(summaries: DebugSessionSummary[]): string {
  if (summaries.length === 0) return "No debug session.";
  return summaries.map(formatSummary).join("\n\n");
}

/** One-screen status for the `/debug` command: the line a person reads first. */
export function formatDebugStatus(
  manager: Pick<DebugSessionManager, "listSessions">,
): string {
  return formatSessionList(manager.listSessions());
}
