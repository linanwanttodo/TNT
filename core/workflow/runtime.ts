import { randomUUID } from "node:crypto";

import {
  executeWorkflowScript,
  parseWorkflowMeta,
  scanWorkflowScript,
  stripWorkflowMeta,
} from "./sandbox";
import { extractJsonFromText, validateAgainstSchema } from "./schema";
import type {
  RunWorkflowOptions,
  WorkflowAgentOptions,
  WorkflowAgentOutcome,
  WorkflowAgentRequest,
  WorkflowEvent,
  WorkflowLimits,
  WorkflowPlan,
  WorkflowRunResult,
  WorkflowRunStatus,
} from "./types";

export const WORKFLOW_DEFAULT_CONCURRENCY = 8;
export const WORKFLOW_DEFAULT_MAX_AGENTS = 200;
const MAX_RETRIES = 3;
const SCRIPT_PREVIEW_LIMIT = 2000;

/** Thrown into the script when the USD/token budget cap is reached. */
export class WorkflowBudgetError extends Error {
  constructor(message: string) {
    super(message);
    this.name = "WorkflowBudgetError";
  }
}

/** Thrown into the script when `maxAgents` would be exceeded. */
export class WorkflowLimitError extends Error {
  constructor(message: string) {
    super(message);
    this.name = "WorkflowLimitError";
  }
}

/** Thrown into the script when the run is cancelled (name: "AbortError"). */
export class WorkflowCancelledError extends Error {
  constructor(message = "workflow run cancelled") {
    super(message);
    this.name = "AbortError";
  }
}

/* ------------------------------------------------------------------ */
/* Helpers                                                             */
/* ------------------------------------------------------------------ */

function errorMessage(error: unknown): string {
  return error instanceof Error ? error.message : String(error);
}

function sanitizeUsageNumber(value: unknown): number {
  return typeof value === "number" && Number.isFinite(value) && value > 0
    ? value
    : 0;
}

interface NormalizedLimits {
  concurrency: number;
  maxAgents: number;
  budgetUsd?: number;
  budgetTokens?: number;
}

function normalizeLimits(limits: WorkflowLimits | undefined): NormalizedLimits {
  const positiveInt = (value: unknown, fallback: number, min: number) =>
    typeof value === "number" && Number.isFinite(value)
      ? Math.max(min, Math.floor(value))
      : fallback;
  const budget = (value: unknown) =>
    typeof value === "number" && Number.isFinite(value) && value >= 0
      ? value
      : undefined;
  return {
    concurrency: positiveInt(
      limits?.concurrency,
      WORKFLOW_DEFAULT_CONCURRENCY,
      1,
    ),
    maxAgents: positiveInt(limits?.maxAgents, WORKFLOW_DEFAULT_MAX_AGENTS, 0),
    budgetUsd: budget(limits?.budgetUsd),
    budgetTokens: budget(limits?.budgetTokens),
  };
}

/** FIFO semaphore; waiters reject when `signal` aborts and never start. */
class Semaphore {
  private available: number;
  private queue: {
    signal: AbortSignal;
    resolve: () => void;
    reject: (error: unknown) => void;
    onAbort: () => void;
  }[] = [];

  constructor(permits: number) {
    this.available = permits;
  }

  acquire(signal: AbortSignal): Promise<void> {
    if (signal.aborted) {
      return Promise.reject(signal.reason ?? new Error("aborted"));
    }
    if (this.available > 0 && this.queue.length === 0) {
      this.available--;
      return Promise.resolve();
    }
    return new Promise<void>((resolve, reject) => {
      const waiter = {
        signal,
        resolve,
        reject,
        onAbort: () => {
          const index = this.queue.indexOf(waiter);
          if (index !== -1) {
            this.queue.splice(index, 1);
          }
          reject(signal.reason ?? new Error("aborted"));
        },
      };
      signal.addEventListener("abort", waiter.onAbort, { once: true });
      this.queue.push(waiter);
    });
  }

  release(): void {
    const waiter = this.queue.shift();
    if (waiter) {
      waiter.signal.removeEventListener("abort", waiter.onAbort);
      waiter.resolve();
      return;
    }
    this.available++;
  }
}

/**
 * The script result must survive JSON round-trip to the host. Functions,
 * symbols, bigints, class instances (Date/Map/…), circular references and
 * non-finite numbers are rejected with an error (run fails) rather than
 * silently degraded; nested `undefined` follows JSON semantics
 * (dropped in objects, null in arrays).
 */
function findUnserializable(
  value: unknown,
  path: string,
  seen: Set<object>,
): string | undefined {
  if (value === undefined || value === null) {
    return undefined;
  }
  switch (typeof value) {
    case "string":
    case "boolean":
      return undefined;
    case "number":
      return Number.isFinite(value)
        ? undefined
        : `${path}: non-finite number is not JSON-serializable`;
    case "function":
    case "symbol":
    case "bigint":
      return `${path}: ${typeof value} is not JSON-serializable`;
    case "object": {
      if (seen.has(value)) {
        return `${path}: circular reference is not JSON-serializable`;
      }
      if (Array.isArray(value)) {
        seen.add(value);
        for (let i = 0; i < value.length; i++) {
          const problem = findUnserializable(value[i], `${path}[${i}]`, seen);
          if (problem) {
            return problem;
          }
        }
        seen.delete(value);
        return undefined;
      }
      const proto: unknown = Object.getPrototypeOf(value);
      const isPlain =
        proto === null ||
        (typeof proto === "object" &&
          proto !== null &&
          Object.getPrototypeOf(proto) === null);
      if (!isPlain) {
        return `${path}: only plain objects are JSON-serializable`;
      }
      seen.add(value);
      for (const [key, entry] of Object.entries(value)) {
        const problem = findUnserializable(entry, `${path}.${key}`, seen);
        if (problem) {
          return problem;
        }
      }
      seen.delete(value);
      return undefined;
    }
    default:
      return `${path}: not JSON-serializable`;
  }
}

/* ------------------------------------------------------------------ */
/* runWorkflow                                                         */
/* ------------------------------------------------------------------ */

/**
 * Execute a workflow script against the host dispatch port.
 *
 * Semantics worth knowing:
 * - Limit/budget errors are thrown into the script and may be caught; a
 *   script that catches them and returns completes normally. User
 *   cancellation cannot be caught away: the final status is "cancelled"
 *   and the result is discarded even if the script returns a value.
 * - The agent whose completion crosses the budget still returns its
 *   result; in-flight agents are aborted and later `agent()` calls throw
 *   {@link WorkflowBudgetError} without dispatching.
 * - `parallel` item failures and `pipeline` stage failures yield `null`
 *   for that item (and a log event), except cancellation, which throws.
 * - Never rejects for script/host-runtime failures — those are reported
 *   via `status`/`error`. It only throws on programmer error (missing
 *   script/dispatch).
 */
export async function runWorkflow(
  opts: RunWorkflowOptions,
): Promise<WorkflowRunResult> {
  if (typeof opts?.script !== "string") {
    throw new TypeError("runWorkflow: opts.script must be a string");
  }
  if (typeof opts?.dispatch !== "function") {
    throw new TypeError("runWorkflow: opts.dispatch must be a function");
  }

  const runId = opts.runId ?? randomUUID();
  const limits = normalizeLimits(opts.limits);
  const meta = opts.meta ?? parseWorkflowMeta(opts.script);

  const usage = { promptTokens: 0, completionTokens: 0, costUsd: 0 };
  const phases: string[] = [];
  const logs: string[] = [];
  let currentPhase: string | undefined;
  let agentsReserved = 0;
  let agentsStarted = 0;
  let agentSequence = 0;
  let finished = false;

  let cancelledByUser = false;
  let budgetError: WorkflowBudgetError | undefined;
  const runAbort = new AbortController();
  let resolveCancel!: () => void;
  const cancelPromise = new Promise<void>((resolve) => {
    resolveCancel = resolve;
  });
  const onUserAbort = () => {
    cancelledByUser = true;
    runAbort.abort(new WorkflowCancelledError());
    resolveCancel();
  };
  if (opts.signal) {
    if (opts.signal.aborted) {
      cancelledByUser = true;
      runAbort.abort(new WorkflowCancelledError());
      resolveCancel();
    } else {
      opts.signal.addEventListener("abort", onUserAbort, { once: true });
    }
  }

  const emit = (event: WorkflowEvent) => {
    if (finished) {
      return;
    }
    try {
      opts.onEvent?.(event);
    } catch {
      // Host event handlers must not break the run.
    }
    try {
      const appended = opts.ledger?.append({ ...event, runId });
      if (appended && typeof appended.catch === "function") {
        appended.catch(() => {});
      }
    } catch {
      // Ledger failures must not break the run.
    }
  };
  const emitLog = (message: string) => {
    logs.push(message);
    emit({ type: "log", message, timestamp: Date.now() });
  };

  const finalize = (
    status: WorkflowRunStatus,
    extra: { result?: unknown; error?: string } = {},
  ): WorkflowRunResult => {
    emit({ type: "run_finished", status, timestamp: Date.now() });
    finished = true;
    opts.signal?.removeEventListener("abort", onUserAbort);
    return {
      runId,
      status,
      result: extra.result,
      error: extra.error,
      agentsStarted,
      usage: { ...usage },
      phases: [...phases],
      logs: [...logs],
    };
  };

  emit({
    type: "run_started",
    runId,
    ...(meta ? { meta } : {}),
    timestamp: Date.now(),
  });

  if (cancelledByUser) {
    return finalize("cancelled", { error: "workflow run cancelled" });
  }

  const scriptBody = stripWorkflowMeta(opts.script);
  const scanError = scanWorkflowScript(scriptBody);
  if (scanError) {
    return finalize("failed", {
      error: `workflow script rejected: ${scanError}`,
    });
  }

  let argsJson: string | undefined;
  if (opts.args !== undefined) {
    try {
      argsJson = JSON.stringify(opts.args);
    } catch {
      argsJson = undefined;
    }
    if (argsJson === undefined) {
      return finalize("failed", {
        error: "workflow args must be JSON-serializable",
      });
    }
  }

  if (opts.confirm) {
    const plan: WorkflowPlan = {
      ...(meta ? { meta } : {}),
      limits: {
        concurrency: limits.concurrency,
        maxAgents: limits.maxAgents,
        ...(limits.budgetUsd !== undefined
          ? { budgetUsd: limits.budgetUsd }
          : {}),
        ...(limits.budgetTokens !== undefined
          ? { budgetTokens: limits.budgetTokens }
          : {}),
      },
      scriptPreview:
        opts.script.length > SCRIPT_PREVIEW_LIMIT
          ? `${opts.script.slice(0, SCRIPT_PREVIEW_LIMIT)}\n…[truncated]`
          : opts.script,
    };
    let confirmed: boolean;
    try {
      const confirmPromise = Promise.resolve(opts.confirm(plan));
      confirmPromise.catch(() => {});
      const outcome = await Promise.race([
        confirmPromise.then(
          (value) => ({ kind: "value" as const, value }),
          (error: unknown) => ({ kind: "error" as const, error }),
        ),
        cancelPromise.then(() => ({ kind: "cancelled" as const })),
      ]);
      if (outcome.kind === "cancelled" || cancelledByUser) {
        return finalize("cancelled", { error: "workflow run cancelled" });
      }
      if (outcome.kind === "error") {
        return finalize("failed", {
          error: `workflow confirm failed: ${errorMessage(outcome.error)}`,
        });
      }
      confirmed = outcome.value;
    } catch (error) {
      return finalize("failed", {
        error: `workflow confirm failed: ${errorMessage(error)}`,
      });
    }
    if (!confirmed) {
      return finalize("rejected", {
        error: "workflow run rejected at confirmation",
      });
    }
  }

  /* ------------------------- script-facing API ------------------------ */

  const semaphore = new Semaphore(limits.concurrency);
  const spentTokens = () => usage.promptTokens + usage.completionTokens;

  const checkBudget = () => {
    if (budgetError) {
      return;
    }
    let message: string | undefined;
    if (limits.budgetUsd !== undefined && usage.costUsd >= limits.budgetUsd) {
      message = `workflow budget exceeded: spent $${usage.costUsd.toFixed(4)} of $${limits.budgetUsd} budget`;
    } else if (
      limits.budgetTokens !== undefined &&
      spentTokens() >= limits.budgetTokens
    ) {
      message = `workflow token budget exceeded: spent ${spentTokens()} of ${limits.budgetTokens} tokens`;
    }
    if (message) {
      budgetError = new WorkflowBudgetError(message);
      // Abort in-flight dispatches; queued agents wake and throw.
      runAbort.abort(budgetError);
    }
  };

  const assertCanDispatch = () => {
    if (cancelledByUser) {
      throw new WorkflowCancelledError();
    }
    checkBudget();
    if (budgetError) {
      throw budgetError;
    }
  };

  const parseAgentOptions = (
    raw: unknown,
  ): Required<Pick<WorkflowAgentOptions, "retries">> &
    WorkflowAgentOptions => {
    if (raw === undefined || raw === null) {
      return { retries: 0 };
    }
    if (typeof raw !== "object" || Array.isArray(raw)) {
      throw new TypeError("agent(prompt, opts): opts must be an object");
    }
    const record = raw as Record<string, unknown>;
    const stringField = (key: string): string | undefined => {
      const value = record[key];
      if (value === undefined) {
        return undefined;
      }
      if (typeof value !== "string") {
        throw new TypeError(`agent opts.${key} must be a string`);
      }
      return value;
    };
    let retries = 0;
    if (record.retries !== undefined) {
      if (
        typeof record.retries !== "number" ||
        !Number.isFinite(record.retries)
      ) {
        throw new TypeError("agent opts.retries must be a number");
      }
      retries = Math.min(MAX_RETRIES, Math.max(0, Math.floor(record.retries)));
    }
    // Clone the schema host-side so the dispatch never receives a
    // sandbox-realm object.
    let schema: unknown;
    if (record.schema !== undefined) {
      try {
        schema = JSON.parse(JSON.stringify(record.schema)) as unknown;
      } catch {
        throw new TypeError("agent opts.schema must be JSON-serializable");
      }
    }
    return {
      agentType: stringField("agentType"),
      model: stringField("model"),
      label: stringField("label"),
      phase: stringField("phase"),
      isolation: stringField("isolation"),
      schema,
      retries,
    };
  };

  const agent = async (
    prompt: unknown,
    rawOpts: unknown,
  ): Promise<unknown> => {
    if (typeof prompt !== "string") {
      throw new TypeError("agent(prompt, opts): prompt must be a string");
    }
    const agentOpts = parseAgentOptions(rawOpts);
    assertCanDispatch();
    if (agentsReserved >= limits.maxAgents) {
      throw new WorkflowLimitError(
        `workflow agent limit exceeded: maxAgents=${limits.maxAgents}`,
      );
    }
    agentsReserved++;
    const id = `agent-${++agentSequence}`;
    const phase = agentOpts.phase ?? currentPhase;

    try {
      await semaphore.acquire(runAbort.signal);
    } catch {
      // Woken by cancellation or budget abort while queued: never starts.
      assertCanDispatch();
      throw new WorkflowCancelledError();
    }

    let started = false;
    let settled = false;
    try {
      for (let attempt = 1; ; attempt++) {
        assertCanDispatch();
        if (!started) {
          started = true;
          agentsStarted++;
          emit({
            type: "agent_started",
            id,
            ...(agentOpts.label !== undefined
              ? { label: agentOpts.label }
              : {}),
            ...(phase !== undefined ? { phase } : {}),
            ...(agentOpts.agentType !== undefined
              ? { agentType: agentOpts.agentType }
              : {}),
            ...(agentOpts.model !== undefined
              ? { model: agentOpts.model }
              : {}),
            timestamp: Date.now(),
          });
        }
        const request: WorkflowAgentRequest = {
          prompt,
          attempt,
          ...(agentOpts.agentType !== undefined
            ? { agentType: agentOpts.agentType }
            : {}),
          ...(agentOpts.model !== undefined
            ? { model: agentOpts.model }
            : {}),
          ...(agentOpts.label !== undefined
            ? { label: agentOpts.label }
            : {}),
          ...(phase !== undefined ? { phase } : {}),
          ...(agentOpts.schema !== undefined
            ? { schema: agentOpts.schema }
            : {}),
          ...(agentOpts.isolation !== undefined
            ? { isolation: agentOpts.isolation }
            : {}),
        };
        try {
          const outcome: WorkflowAgentOutcome = await opts.dispatch(
            request,
            runAbort.signal,
          );
          if (
            typeof outcome !== "object" ||
            outcome === null ||
            typeof outcome.text !== "string"
          ) {
            throw new Error(
              "workflow dispatch returned an invalid outcome (expected { text: string })",
            );
          }
          usage.promptTokens += sanitizeUsageNumber(
            outcome.usage?.promptTokens,
          );
          usage.completionTokens += sanitizeUsageNumber(
            outcome.usage?.completionTokens,
          );
          usage.costUsd += sanitizeUsageNumber(outcome.usage?.costUsd);
          // Crossing the budget aborts in-flight agents but does not
          // invalidate this completed result.
          checkBudget();

          let value: unknown;
          if (agentOpts.schema !== undefined) {
            let structured: unknown;
            if (outcome.structured !== undefined) {
              structured = outcome.structured;
            } else {
              const extracted = extractJsonFromText(outcome.text);
              if (!extracted.ok) {
                throw new Error(
                  "agent outcome did not contain JSON matching the requested schema",
                );
              }
              structured = extracted.value;
            }
            const errors = validateAgainstSchema(
              structured,
              agentOpts.schema,
            );
            if (errors.length > 0) {
              throw new Error(
                `agent outcome failed schema validation: ${errors.join("; ")}`,
              );
            }
            value = structured;
          } else {
            value = outcome.text;
          }
          settled = true;
          emit({
            type: "agent_finished",
            id,
            ...(outcome.usage ? { usage: outcome.usage } : {}),
            timestamp: Date.now(),
          });
          return value;
        } catch (error) {
          if (cancelledByUser) {
            settled = true;
            emit({
              type: "agent_failed",
              id,
              error: "workflow run cancelled",
              timestamp: Date.now(),
            });
            throw new WorkflowCancelledError();
          }
          if (budgetError) {
            settled = true;
            emit({
              type: "agent_failed",
              id,
              error: budgetError.message,
              timestamp: Date.now(),
            });
            throw budgetError;
          }
          if (attempt <= agentOpts.retries) {
            continue;
          }
          settled = true;
          emit({
            type: "agent_failed",
            id,
            error: errorMessage(error),
            timestamp: Date.now(),
          });
          throw error instanceof Error ? error : new Error(String(error));
        }
      }
    } catch (error) {
      // assertCanDispatch can throw between retries (budget crossed or
      // cancelled by another agent) after agent_started was emitted.
      if (started && !settled) {
        emit({
          type: "agent_failed",
          id,
          error: errorMessage(error),
          timestamp: Date.now(),
        });
      }
      throw error;
    } finally {
      semaphore.release();
    }
  };

  const parallel = async (thunks: unknown): Promise<unknown[]> => {
    if (!Array.isArray(thunks)) {
      throw new TypeError("parallel(thunks): thunks must be an array");
    }
    for (const thunk of thunks) {
      if (typeof thunk !== "function") {
        throw new TypeError(
          "parallel(thunks): every item must be a function",
        );
      }
    }
    return Promise.all(
      thunks.map(async (thunk, index) => {
        try {
          return await (thunk as () => unknown)();
        } catch (error) {
          if (cancelledByUser) {
            throw new WorkflowCancelledError();
          }
          emitLog(`parallel item ${index} failed: ${errorMessage(error)}`);
          return null;
        }
      }),
    );
  };

  const pipeline = async (
    items: unknown,
    stages: unknown[],
  ): Promise<unknown[]> => {
    if (!Array.isArray(items)) {
      throw new TypeError("pipeline(items, ...stages): items must be an array");
    }
    for (const stage of stages) {
      if (typeof stage !== "function") {
        throw new TypeError(
          "pipeline(items, ...stages): every stage must be a function",
        );
      }
    }
    // No barrier: each item flows through the stages independently;
    // the agent semaphore is the only concurrency bound.
    return Promise.all(
      items.map(async (item, index) => {
        let prev: unknown = item;
        for (const stage of stages) {
          try {
            prev = await (
              stage as (
                prev: unknown,
                item: unknown,
                index: number,
              ) => unknown
            )(prev, item, index);
          } catch (error) {
            if (cancelledByUser) {
              throw new WorkflowCancelledError();
            }
            emitLog(
              `pipeline item ${index} failed: ${errorMessage(error)}`,
            );
            return null;
          }
        }
        return prev;
      }),
    );
  };

  const phase = (title: unknown) => {
    if (typeof title !== "string") {
      throw new TypeError("phase(title): title must be a string");
    }
    currentPhase = title;
    if (!phases.includes(title)) {
      phases.push(title);
    }
    emit({ type: "phase", title, timestamp: Date.now() });
  };

  const log = (message: unknown) => {
    let text: string;
    if (typeof message === "string") {
      text = message;
    } else {
      try {
        text = JSON.stringify(message) ?? String(message);
      } catch {
        text = String(message);
      }
    }
    emitLog(text);
  };

  /* ------------------------------ execute ----------------------------- */

  const scriptPromise = executeWorkflowScript(scriptBody, {
    agent,
    parallel,
    pipeline,
    phase,
    log,
    argsJson,
    budget: {
      totalUsd: limits.budgetUsd,
      totalTokens: limits.budgetTokens,
      spentUsd: () => usage.costUsd,
      spentTokens,
      remainingUsd: () =>
        limits.budgetUsd === undefined
          ? undefined
          : limits.budgetUsd - usage.costUsd,
    },
  });
  // If cancellation wins the race the script may still settle later;
  // its events/usage are dropped by the finished guard.
  scriptPromise.catch(() => {});

  const outcome = await Promise.race([
    scriptPromise.then(
      (value) => ({ kind: "value" as const, value }),
      (error: unknown) => ({ kind: "error" as const, error }),
    ),
    cancelPromise.then(() => ({ kind: "cancelled" as const })),
  ]);

  if (outcome.kind === "cancelled" || cancelledByUser) {
    return finalize("cancelled", { error: "workflow run cancelled" });
  }
  if (outcome.kind === "error") {
    return finalize("failed", { error: errorMessage(outcome.error) });
  }
  if (outcome.value === undefined) {
    return finalize("completed", { result: undefined });
  }
  const problem = findUnserializable(outcome.value, "result", new Set());
  if (problem) {
    return finalize("failed", {
      error: `workflow result is not serializable: ${problem}`,
    });
  }
  return finalize("completed", {
    result: JSON.parse(JSON.stringify(outcome.value)) as unknown,
  });
}
