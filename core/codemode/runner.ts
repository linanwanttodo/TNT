import { executeWorkflowScript, scanWorkflowScript } from "../workflow/sandbox";

/**
 * Code Mode (read-only pilot): the model writes a short program that
 * composes read-only tools with loops/branches/concurrency; intermediate
 * results stay in script variables and only the return value enters the
 * conversation. Execution reuses the workflow sandbox wholesale (worker
 * isolation, heartbeat watchdog, escape scan, JSON-only boundary): the
 * `tools.*` surface is a host-generated prelude whose calls ride the
 * sandbox `agent()` RPC channel as a JSON envelope. The host bridge
 * accepts ONLY that envelope for allowlisted tools, so a script calling
 * `agent()` directly with a free-form prompt gets a refusal, not a
 * subagent. Permission checks happen host-side per call in the dispatch
 * the caller supplies; this module owns caps, accounting and the error
 * envelope.
 */

export interface CodeToolCallRecord {
  tool: string;
  ok: boolean;
  denied?: boolean;
  resultChars: number;
  error?: string;
}

export interface CodeModeMetrics {
  success: boolean;
  durationMs: number;
  calls: number;
  denied: number;
  errors: number;
  /** Total characters tool results produced inside the runtime. */
  intermediateChars: number;
  /** Characters actually returned to the conversation. */
  returnedChars: number;
  /** intermediate / returned; >1 means filtering saved context. */
  filterRatio: number;
}

export interface CodeModeResult {
  value: unknown;
  logs: string[];
  calls: CodeToolCallRecord[];
  metrics: CodeModeMetrics;
}

export type CodeToolDispatch = (
  tool: string,
  args: Record<string, unknown>,
  signal: AbortSignal,
) => Promise<string>;

export interface RunCodeScriptOptions {
  /** Allowlisted tool names the script may call via tools.<name>. */
  tools: string[];
  dispatch: CodeToolDispatch;
  signal?: AbortSignal;
  maxCalls?: number;
  /** Denied calls tolerated before the run is cut off (retry-storm guard). */
  maxDenied?: number;
  syncTimeoutMs?: number;
  wallTimeoutMs?: number;
  maxReturnChars?: number;
}

const ENVELOPE_MARKER = "__tnt_code_tool__";

function toolPrelude(tools: string[]): string {
  const entries = tools
    .map(
      (name) =>
        `${JSON.stringify(name)}: async (args) => {` +
        ` const reply = await __rawAgent(JSON.stringify({${ENVELOPE_MARKER}:1,tool:${JSON.stringify(name)},args:args ?? {}}));` +
        ` if (reply && reply.__codeError) { const e = new Error(reply.__codeError); e.name = reply.__codeErrorName || "Error"; throw e; }` +
        ` return reply ? reply.text : ""; }`,
    )
    .join(",\n");
  // Freeze the surface and hide the raw channel from casual reach. The
  // host envelope check is the real boundary; this is ergonomics.
  return [
    `const __rawAgent = agent;`,
    `const tools = Object.freeze({${entries}});`,
    `globalThis.agent = undefined;`,
  ].join("\n");
}

export async function runCodeScript(
  script: string,
  options: RunCodeScriptOptions,
): Promise<CodeModeResult> {
  const started = Date.now();
  const maxCalls = options.maxCalls ?? 100;
  const maxDenied = options.maxDenied ?? 3;
  const maxReturnChars = options.maxReturnChars ?? 16_000;
  const allowlist = new Set(options.tools);
  const calls: CodeToolCallRecord[] = [];
  const logs: string[] = [];
  let denied = 0;
  let intermediateChars = 0;

  const scanError = scanWorkflowScript(script);
  if (scanError) {
    throw new Error(`Code script rejected: ${scanError}`);
  }

  const finish = (value: unknown, success: boolean): CodeModeResult => {
    const returnedChars =
      typeof value === "string"
        ? value.length
        : (JSON.stringify(value)?.length ?? 0);
    return {
      value,
      logs,
      calls,
      metrics: {
        success,
        durationMs: Date.now() - started,
        calls: calls.length,
        denied,
        errors: calls.filter((c) => !c.ok && !c.denied).length,
        intermediateChars,
        returnedChars,
        filterRatio:
          returnedChars > 0
            ? Math.round((intermediateChars / returnedChars) * 100) / 100
            : intermediateChars,
      },
    };
  };

  try {
    const value = await executeWorkflowScript(
      `${toolPrelude(options.tools)}\n${script}`,
      {
        agent: async (prompt) => {
          let envelope: Record<string, unknown>;
          try {
            envelope = JSON.parse(prompt) as Record<string, unknown>;
          } catch {
            throw new Error(
              "direct agent() calls are not available in Code scripts; use tools.*",
            );
          }
          if (envelope[ENVELOPE_MARKER] !== 1) {
            throw new Error(
              "direct agent() calls are not available in Code scripts; use tools.*",
            );
          }
          const tool = String(envelope.tool ?? "");
          const args =
            envelope.args && typeof envelope.args === "object"
              ? (envelope.args as Record<string, unknown>)
              : {};
          if (!allowlist.has(tool)) {
            denied++;
            calls.push({
              tool,
              ok: false,
              denied: true,
              resultChars: 0,
              error: "not in read-only pilot set",
            });
            return {
              __codeError: `tool "${tool}" is not in the read-only Code pilot set (${[...allowlist].join(", ")})`,
              __codeErrorName: "PermissionDenied",
            };
          }
          if (calls.length >= maxCalls) {
            return {
              __codeError: `Code script exceeded ${maxCalls} tool calls`,
              __codeErrorName: "CallLimitExceeded",
            };
          }
          if (denied > maxDenied) {
            return {
              __codeError: `Code script cut off after ${denied} denied calls`,
              __codeErrorName: "PermissionDenied",
            };
          }
          try {
            const text = await options.dispatch(
              tool,
              args,
              options.signal ?? new AbortController().signal,
            );
            intermediateChars += text.length;
            calls.push({ tool, ok: true, resultChars: text.length });
            return { text };
          } catch (error) {
            const message =
              error instanceof Error ? error.message : String(error);
            const isDenied =
              error instanceof Error && error.name === "PermissionDenied";
            if (isDenied) denied++;
            calls.push({
              tool,
              ok: false,
              denied: isDenied,
              resultChars: 0,
              error: message,
            });
            return {
              __codeError: message,
              __codeErrorName: isDenied ? "PermissionDenied" : "ToolError",
            };
          }
        },
        phase: () => {},
        log: (message) => {
          if (logs.length < 100) logs.push(message.slice(0, 500));
        },
        argsJson: undefined,
        budget: {
          totalUsd: undefined,
          totalTokens: undefined,
          spentUsd: () => 0,
          spentTokens: () => 0,
        },
      },
      {
        signal: options.signal,
        syncTimeoutMs: options.syncTimeoutMs ?? 10_000,
        wallTimeoutMs: options.wallTimeoutMs ?? 120_000,
      },
    );

    const serialized =
      typeof value === "string" ? value : JSON.stringify(value);
    if (serialized !== undefined && serialized.length > maxReturnChars) {
      const truncated =
        serialized.slice(0, maxReturnChars) +
        `\n[Code result truncated: ${serialized.length} chars total, return a compact synthesis instead]`;
      return finish(truncated, true);
    }
    return finish(value, true);
  } catch (error) {
    const message = error instanceof Error ? error.message : String(error);
    const completed = calls
      .map(
        (c, i) =>
          `${i + 1}. ${c.tool} ${c.ok ? "ok" : c.denied ? "denied" : "error"} (${c.resultChars} chars)`,
      )
      .join("\n");
    const enriched = new Error(
      `Code script failed: ${message}` +
        (completed
          ? `\nCompleted calls:\n${completed}`
          : "\nNo tool calls completed.") +
        (logs.length ? `\nScript logs:\n${logs.join("\n")}` : ""),
    );
    enriched.name = error instanceof Error ? error.name : "Error";
    // Attach accounting so callers can record metrics for failed runs too.
    (enriched as Error & { codeMode?: CodeModeResult }).codeMode = finish(
      undefined,
      false,
    );
    throw enriched;
  }
}
