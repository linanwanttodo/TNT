import { randomUUID } from "node:crypto";

import {
  executeWorkflowScript,
  parseWorkflowMeta,
  scanWorkflowScript,
  stripWorkflowMeta,
  WorkflowScriptTimeoutError,
} from "./sandbox";
import { extractJsonFromText, validateAgainstSchema } from "./schema";
import type {
  RunWorkflowOptions,
  WorkflowAgentOptions,
  WorkflowAgentOutcome,
  WorkflowAgentProgress,
  WorkflowAgentRequest,
  WorkflowEvent,
  WorkflowLimits,
  WorkflowMeta,
  WorkflowPlan,
  WorkflowRunResult,
  WorkflowRunStatus,
  WorkflowToolCallInfo,
} from "./types";

export const WORKFLOW_DEFAULT_CONCURRENCY = 8;
export const WORKFLOW_DEFAULT_MAX_AGENTS = 200;
const MAX_RETRIES = 3;
const SCRIPT_PREVIEW_LIMIT = 2000;
/** Retained log lines per run (the sandbox caps forwarding at the same
 * bound; this is the host-side belt for the result/ledger). */
const MAX_LOGS = 1000;
const MAX_LOG_CHARS = 4000;
const MAX_PHASES = 100;
/** Tool calls retained per agent on the timeline / final event. */
const MAX_TOOL_CALLS_PER_AGENT = 200;
/** One coalesced output-delta event carries at most this many chars. */
const MAX_OUTPUT_DELTA_CHARS = 4000;
/** Output deltas flush at most this often per agent (structural
 * progress — tool calls, model, session — is never delayed). */
const OUTPUT_FLUSH_MS = 250;
/** How long finalize waits for aborted in-flight dispatches to settle
 * (and book their usage) before giving up on them. */
const SETTLE_GRACE_MS = 2_000;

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

interface UsageTotals {
  promptTokens: number;
  completionTokens: number;
  costUsd: number;
}

/**
 * Usage a dispatch reported, on success or attached to its rejection
 * (`error.usage`). Failed agents still spent money; booking only
 * successes let a run of failures sail past the budget cap uncounted.
 */
function usageOf(source: unknown): UsageTotals {
  const usage =
    typeof source === "object" && source !== null
      ? (source as { usage?: unknown }).usage
      : undefined;
  const record =
    typeof usage === "object" && usage !== null
      ? (usage as Record<string, unknown>)
      : {};
  return {
    promptTokens: sanitizeUsageNumber(record.promptTokens),
    completionTokens: sanitizeUsageNumber(record.completionTokens),
    costUsd: sanitizeUsageNumber(record.costUsd),
  };
}

function hasUsage(totals: UsageTotals): boolean {
  return (
    totals.promptTokens > 0 || totals.completionTokens > 0 || totals.costUsd > 0
  );
}

/** Detail a dispatch reported about its agent (progress, outcome, or a
 * rejection's attached fields), sanitized before it reaches the timeline. */
interface AgentDetail {
  sessionId?: string;
  sessionOpenable?: boolean;
  model?: string;
  toolCalls: WorkflowToolCallInfo[];
}

function cleanShortString(value: unknown): string | undefined {
  return typeof value === "string" && value.trim()
    ? value.slice(0, 200)
    : undefined;
}

function cleanToolCall(value: unknown): WorkflowToolCallInfo | undefined {
  if (typeof value !== "object" || value === null) {
    return undefined;
  }
  const record = value as Record<string, unknown>;
  const id = cleanShortString(record.id);
  const name = cleanShortString(record.name);
  if (!id || !name) {
    return undefined;
  }
  const status =
    record.status === "completed" || record.status === "failed"
      ? record.status
      : "running";
  return { id, name, status };
}

/** Merge one reported tool call into the agent's list (by id). */
function mergeToolCall(detail: AgentDetail, call: WorkflowToolCallInfo): void {
  const existing = detail.toolCalls.find((entry) => entry.id === call.id);
  if (existing) {
    existing.name = call.name;
    existing.status = call.status;
  } else if (detail.toolCalls.length < MAX_TOOL_CALLS_PER_AGENT) {
    detail.toolCalls.push({ ...call });
  }
}

/**
 * Fold detail fields from an outcome or a rejection into `detail`.
 * Only fields actually present overwrite; nothing is synthesized.
 */
function absorbDetail(detail: AgentDetail, source: unknown): void {
  if (typeof source !== "object" || source === null) {
    return;
  }
  const record = source as Record<string, unknown>;
  const sessionId = cleanShortString(record.sessionId);
  if (sessionId) {
    detail.sessionId = sessionId;
    detail.sessionOpenable = record.sessionOpenable === true;
  }
  const model = cleanShortString(record.model);
  if (model) {
    detail.model = model;
  }
  if (Array.isArray(record.toolCalls)) {
    for (const entry of record.toolCalls) {
      const call = cleanToolCall(entry);
      if (call) {
        mergeToolCall(detail, call);
      }
    }
  }
}

/** Detail fields for a finished/failed event, omitting what is unknown. */
function detailFields(detail: AgentDetail): {
  sessionId?: string;
  sessionOpenable?: boolean;
  model?: string;
  toolCalls?: WorkflowToolCallInfo[];
} {
  return {
    ...(detail.sessionId ? { sessionId: detail.sessionId } : {}),
    ...(detail.sessionId && detail.sessionOpenable
      ? { sessionOpenable: true }
      : {}),
    ...(detail.model ? { model: detail.model } : {}),
    ...(detail.toolCalls.length > 0
      ? { toolCalls: detail.toolCalls.map((call) => ({ ...call })) }
      : {}),
  };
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

  /** Synchronous fast path so concurrently launched agent() calls all
   * reach dispatch in the same tick (a fast sibling must not budget-
   * block a sibling the script already launched concurrently). */
  tryAcquire(): boolean {
    if (this.available > 0 && this.queue.length === 0) {
      this.available--;
      return true;
    }
    return false;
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

type ParsedAgentOptions = Required<Pick<WorkflowAgentOptions, "retries">> &
  WorkflowAgentOptions;

function parseAgentOptions(raw: unknown): ParsedAgentOptions {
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
}

function agentStartedEvent(
  id: string,
  agentOpts: ParsedAgentOptions,
  phase: string | undefined,
): WorkflowEvent {
  return {
    type: "agent_started",
    id,
    ...(agentOpts.label !== undefined ? { label: agentOpts.label } : {}),
    ...(phase !== undefined ? { phase } : {}),
    ...(agentOpts.agentType !== undefined
      ? { agentType: agentOpts.agentType }
      : {}),
    ...(agentOpts.model !== undefined ? { model: agentOpts.model } : {}),
    timestamp: Date.now(),
  };
}

function agentRequest(
  prompt: string,
  attempt: number,
  agentOpts: ParsedAgentOptions,
  phase: string | undefined,
): WorkflowAgentRequest {
  return {
    prompt,
    attempt,
    ...(agentOpts.agentType !== undefined
      ? { agentType: agentOpts.agentType }
      : {}),
    ...(agentOpts.model !== undefined ? { model: agentOpts.model } : {}),
    ...(agentOpts.label !== undefined ? { label: agentOpts.label } : {}),
    ...(phase !== undefined ? { phase } : {}),
    ...(agentOpts.schema !== undefined ? { schema: agentOpts.schema } : {}),
    ...(agentOpts.isolation !== undefined
      ? { isolation: agentOpts.isolation }
      : {}),
  };
}

function agentFinishedEvent(
  id: string,
  agentUsage: UsageTotals,
  detail: AgentDetail,
): WorkflowEvent {
  return {
    type: "agent_finished",
    id,
    ...(hasUsage(agentUsage) ? { usage: { ...agentUsage } } : {}),
    ...detailFields(detail),
    timestamp: Date.now(),
  };
}

function agentFailedEvent(
  id: string,
  error: string,
  agentUsage: UsageTotals,
  detail: AgentDetail,
): WorkflowEvent {
  return {
    type: "agent_failed",
    id,
    error,
    ...(hasUsage(agentUsage) ? { usage: { ...agentUsage } } : {}),
    ...detailFields(detail),
    timestamp: Date.now(),
  };
}

/** Validate/parse an outcome's structured payload against the workflow schema. */
function resolveAgentOutcomeValue(
  outcome: WorkflowAgentOutcome,
  schema: unknown,
): unknown {
  if (schema === undefined) {
    return outcome.text;
  }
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
  const errors = validateAgainstSchema(structured, schema);
  if (errors.length > 0) {
    throw new Error(
      `agent outcome failed schema validation: ${errors.join("; ")}`,
    );
  }
  return structured;
}

class WorkflowRun {
  private readonly opts: RunWorkflowOptions;
  private readonly runId: string;
  private readonly limits: NormalizedLimits;
  private readonly meta: WorkflowMeta | undefined;
  private readonly usage: UsageTotals = {
    promptTokens: 0,
    completionTokens: 0,
    costUsd: 0,
  };
  private readonly phases: string[] = [];
  private readonly logs: string[] = [];
  private currentPhase: string | undefined;
  private agentsReserved = 0;
  private agentsStarted = 0;
  private agentSequence = 0;
  private finished = false;
  private cancelledByUser = false;
  private budgetError: WorkflowBudgetError | undefined;
  private readonly runAbort = new AbortController();
  private readonly cancelPromise: Promise<void>;
  private resolveCancel!: () => void;
  private readonly onUserAbort = () => {
    this.cancelledByUser = true;
    this.runAbort.abort(new WorkflowCancelledError());
    this.resolveCancel();
  };
  private logsTruncated = false;
  private budgetInFlight = 0;
  private maxObservedCostUsd = 0;
  private maxObservedTokens = 0;
  private usageObserved = false;
  private readonly budgetWaiters: {
    resolve: () => void;
    reject: (error: unknown) => void;
    onAbort: () => void;
  }[] = [];
  private readonly semaphore: Semaphore;
  private readonly inFlightAgents = new Set<Promise<unknown>>();

  constructor(opts: RunWorkflowOptions) {
    if (typeof opts?.script !== "string") {
      throw new TypeError("runWorkflow: opts.script must be a string");
    }
    if (typeof opts?.dispatch !== "function") {
      throw new TypeError("runWorkflow: opts.dispatch must be a function");
    }

    this.opts = opts;
    this.runId = opts.runId ?? randomUUID();
    this.limits = normalizeLimits(opts.limits);
    this.meta = opts.meta ?? parseWorkflowMeta(opts.script);
    this.semaphore = new Semaphore(this.limits.concurrency);

    this.cancelPromise = new Promise<void>((resolve) => {
      this.resolveCancel = resolve;
    });
    if (opts.signal) {
      if (opts.signal.aborted) {
        this.cancelledByUser = true;
        this.runAbort.abort(new WorkflowCancelledError());
        this.resolveCancel();
      } else {
        opts.signal.addEventListener("abort", this.onUserAbort, { once: true });
      }
    }
  }

  private emit(event: WorkflowEvent): void {
    if (this.finished) {
      return;
    }
    try {
      this.opts.onEvent?.(event);
    } catch {
      // Host event handlers must not break the run.
    }
    try {
      // Output deltas are live-only (see the agent_progress event doc):
      // the ledger keeps the structural timeline, not a token stream.
      // A progress event carrying nothing but output writes no line.
      let ledgerEvent: WorkflowEvent = event;
      if (event.type === "agent_progress" && event.outputDelta !== undefined) {
        const { outputDelta: _dropped, ...rest } = event;
        if (
          rest.sessionId === undefined &&
          rest.model === undefined &&
          rest.toolCall === undefined
        ) {
          return;
        }
        ledgerEvent = rest;
      }
      const appended = this.opts.ledger?.append({
        ...ledgerEvent,
        runId: this.runId,
      });
      if (appended && typeof appended.catch === "function") {
        appended.catch(() => {});
      }
    } catch {
      // Ledger failures must not break the run.
    }
  }

  private emitLog(message: string): void {
    if (this.logs.length >= MAX_LOGS) {
      if (!this.logsTruncated) {
        this.logsTruncated = true;
        const marker = `[workflow logs truncated at ${MAX_LOGS} entries]`;
        this.logs.push(marker);
        this.emit({ type: "log", message: marker, timestamp: Date.now() });
      }
      return;
    }
    const text = message.slice(0, MAX_LOG_CHARS);
    this.logs.push(text);
    this.emit({ type: "log", message: text, timestamp: Date.now() });
  }

  private finalize(
    status: WorkflowRunStatus,
    extra: { result?: unknown; error?: string } = {},
  ): WorkflowRunResult {
    this.emit({ type: "run_finished", status, timestamp: Date.now() });
    this.finished = true;
    this.opts.signal?.removeEventListener("abort", this.onUserAbort);
    return {
      runId: this.runId,
      status,
      result: extra.result,
      error: extra.error,
      agentsStarted: this.agentsStarted,
      usage: { ...this.usage },
      phases: [...this.phases],
      logs: [...this.logs],
    };
  }

  private spentTokens(): number {
    return this.usage.promptTokens + this.usage.completionTokens;
  }

  private checkBudget(): void {
    if (this.budgetError) {
      return;
    }
    let message: string | undefined;
    if (
      this.limits.budgetUsd !== undefined &&
      this.usage.costUsd >= this.limits.budgetUsd
    ) {
      message = `workflow budget exceeded: spent $${this.usage.costUsd.toFixed(4)} of $${this.limits.budgetUsd} budget`;
    } else if (
      this.limits.budgetTokens !== undefined &&
      this.spentTokens() >= this.limits.budgetTokens
    ) {
      message = `workflow token budget exceeded: spent ${this.spentTokens()} of ${this.limits.budgetTokens} tokens`;
    }
    if (message) {
      this.budgetError = new WorkflowBudgetError(message);
      // Abort in-flight dispatches; queued agents wake and throw.
      this.runAbort.abort(this.budgetError);
    }
  }

  private assertCanDispatch(): void {
    if (this.cancelledByUser) {
      throw new WorkflowCancelledError();
    }
    this.checkBudget();
    if (this.budgetError) {
      throw this.budgetError;
    }
  }

  /* Budget reservation gate (I22): checking the cap only before/after
   * dispatch let N concurrent agents each spend past it. There is no
   * pre-dispatch cost estimate in core, so each dispatch reserves an
   * estimate up front: before any agent has reported usage the first
   * dispatch reserves the whole remaining budget (serializing the
   * first wave); afterwards the unit estimate is the largest observed
   * single-agent spend, and a new dispatch starts only while
   * spent + (inFlight + 1) * unit fits the cap. One agent is always
   * allowed when nothing is in flight and the cap is not yet reached,
   * so overspend is bounded by roughly one agent, never by the
   * concurrency width. */
  private canReserveBudget(): boolean {
    if (this.budgetInFlight === 0) {
      return true;
    }
    if (this.limits.budgetUsd !== undefined) {
      // A zero unit after usage was observed means the provider reports no
      // cost (local models, failures without usage); reserving the whole cap
      // then would serialize every later dispatch for nothing.
      const unit = this.usageObserved
        ? this.maxObservedCostUsd
        : this.limits.budgetUsd;
      if (
        unit > 0 &&
        this.usage.costUsd + (this.budgetInFlight + 1) * unit >
          this.limits.budgetUsd
      ) {
        return false;
      }
    }
    if (this.limits.budgetTokens !== undefined) {
      const unit = this.usageObserved
        ? this.maxObservedTokens
        : this.limits.budgetTokens;
      if (
        unit > 0 &&
        this.spentTokens() + (this.budgetInFlight + 1) * unit >
          this.limits.budgetTokens
      ) {
        return false;
      }
    }
    return true;
  }

  private get hasBudgetCap(): boolean {
    return (
      this.limits.budgetUsd !== undefined ||
      this.limits.budgetTokens !== undefined
    );
  }

  private async acquireBudgetReservation(): Promise<void> {
    if (!this.hasBudgetCap) {
      return;
    }
    this.assertCanDispatch();
    if (this.budgetWaiters.length === 0 && this.canReserveBudget()) {
      this.budgetInFlight++;
      return;
    }
    await new Promise<void>((resolve, reject) => {
      const waiter = {
        resolve,
        reject,
        onAbort: () => {
          const index = this.budgetWaiters.indexOf(waiter);
          if (index !== -1) {
            this.budgetWaiters.splice(index, 1);
          }
          reject(this.runAbort.signal.reason ?? new Error("aborted"));
        },
      };
      this.runAbort.signal.addEventListener("abort", waiter.onAbort, {
        once: true,
      });
      this.budgetWaiters.push(waiter);
    });
    // Woken by releaseBudgetReservation with a slot already counted.
    try {
      this.assertCanDispatch();
    } catch (error) {
      this.releaseBudgetReservation();
      throw error;
    }
  }

  private releaseBudgetReservation(): void {
    if (!this.hasBudgetCap) {
      return;
    }
    this.budgetInFlight--;
    while (this.budgetWaiters.length > 0 && this.canReserveBudget()) {
      const waiter = this.budgetWaiters.shift()!;
      this.runAbort.signal.removeEventListener("abort", waiter.onAbort);
      this.budgetInFlight++;
      waiter.resolve();
    }
  }

  private async agent(prompt: unknown, rawOpts: unknown): Promise<unknown> {
    if (typeof prompt !== "string") {
      throw new TypeError("agent(prompt, opts): prompt must be a string");
    }
    const agentOpts = parseAgentOptions(rawOpts);
    this.assertCanDispatch();
    if (this.agentsReserved >= this.limits.maxAgents) {
      throw new WorkflowLimitError(
        `workflow agent limit exceeded: maxAgents=${this.limits.maxAgents}`,
      );
    }
    this.agentsReserved++;
    const id = `agent-${++this.agentSequence}`;
    const phase = agentOpts.phase ?? this.currentPhase;

    if (!this.semaphore.tryAcquire()) {
      try {
        await this.semaphore.acquire(this.runAbort.signal);
      } catch {
        // Woken by cancellation or budget abort while queued: never starts.
        this.assertCanDispatch();
        throw new WorkflowCancelledError();
      }
    }

    try {
      await this.acquireBudgetReservation();
    } catch (error) {
      this.semaphore.release();
      // Woken by cancellation or budget abort while queued for budget:
      // never dispatched.
      this.assertCanDispatch();
      throw error instanceof Error ? error : new WorkflowCancelledError();
    }
    let started = false;
    let settled = false;
    // Usage across all attempts of this agent() call, for the timeline
    // event; the run totals are booked per attempt as usage is reported.
    const agentUsage: UsageTotals = {
      promptTokens: 0,
      completionTokens: 0,
      costUsd: 0,
    };
    const bookUsage = (source: unknown): void => {
      const reported = usageOf(source);
      this.usage.promptTokens += reported.promptTokens;
      this.usage.completionTokens += reported.completionTokens;
      this.usage.costUsd += reported.costUsd;
      agentUsage.promptTokens += reported.promptTokens;
      agentUsage.completionTokens += reported.completionTokens;
      agentUsage.costUsd += reported.costUsd;
      this.maxObservedCostUsd = Math.max(
        this.maxObservedCostUsd,
        agentUsage.costUsd,
      );
      this.maxObservedTokens = Math.max(
        this.maxObservedTokens,
        agentUsage.promptTokens + agentUsage.completionTokens,
      );
      this.usageObserved = true;
      // Crossing the cap aborts in-flight dispatches immediately and
      // assertCanDispatch blocks every later agent() before dispatch.
      // Failure usage is booked too so failures cannot spend past the
      // cap uncounted. The reservation gate bounds how many agents can
      // be in flight against the remaining budget in the first place.
      this.checkBudget();
    };
    // Detail the host reported about this agent (resolved model, child
    // session, tool calls), accumulated across attempts for the final
    // event; live reports also emit agent_progress as they arrive.
    const detail: AgentDetail = { toolCalls: [] };
    let pendingOutput = "";
    let outputFlushTimer: ReturnType<typeof setTimeout> | undefined;
    const flushOutput = () => {
      if (outputFlushTimer !== undefined) {
        clearTimeout(outputFlushTimer);
        outputFlushTimer = undefined;
      }
      if (!pendingOutput || settled) {
        pendingOutput = "";
        return;
      }
      const pending = pendingOutput;
      pendingOutput = "";
      for (
        let offset = 0;
        offset < pending.length;
        offset += MAX_OUTPUT_DELTA_CHARS
      ) {
        this.emit({
          type: "agent_progress",
          id,
          outputDelta: pending.slice(offset, offset + MAX_OUTPUT_DELTA_CHARS),
          timestamp: Date.now(),
        });
      }
    };
    const report = (progress: WorkflowAgentProgress): void => {
      // Reports before agent_started or after settling are dropped: the
      // timeline must not show progress for an agent that has not begun
      // (queued) or has already finished.
      if (!started || settled || this.finished) {
        return;
      }
      if (typeof progress !== "object" || progress === null) {
        return;
      }
      const sessionId = cleanShortString(progress.sessionId);
      const model = cleanShortString(progress.model);
      const toolCall = cleanToolCall(progress.toolCall);
      const structural =
        sessionId !== undefined ||
        model !== undefined ||
        toolCall !== undefined;
      if (structural) {
        absorbDetail(detail, progress);
        if (toolCall) {
          mergeToolCall(detail, toolCall);
        }
        this.emit({
          type: "agent_progress",
          id,
          ...(sessionId ? { sessionId } : {}),
          ...(sessionId && progress.sessionOpenable === true
            ? { sessionOpenable: true }
            : {}),
          ...(model ? { model } : {}),
          ...(toolCall ? { toolCall } : {}),
          timestamp: Date.now(),
        });
      }
      if (typeof progress.outputDelta === "string" && progress.outputDelta) {
        pendingOutput += progress.outputDelta;
        if (outputFlushTimer === undefined) {
          outputFlushTimer = setTimeout(flushOutput, OUTPUT_FLUSH_MS);
          // A pending flush must never hold the host process open.
          outputFlushTimer.unref?.();
        }
      }
    };
    try {
      for (let attempt = 1; ; attempt++) {
        this.assertCanDispatch();
        if (!started) {
          started = true;
          this.agentsStarted++;
          this.emit(agentStartedEvent(id, agentOpts, phase));
        }
        const request = agentRequest(prompt, attempt, agentOpts, phase);
        // assertCanDispatch above guarantees no budget error yet; one
        // appearing while this dispatch is in flight was crossed by a
        // sibling, which aborted this dispatch's signal.
        let budgetCrossedBySibling = false;
        try {
          const outcome: WorkflowAgentOutcome = await this.opts.dispatch(
            request,
            this.runAbort.signal,
            report,
          );
          absorbDetail(detail, outcome);
          budgetCrossedBySibling = this.budgetError !== undefined;
          // Book usage even for a malformed outcome: the spend happened.
          bookUsage(outcome);
          if (
            typeof outcome !== "object" ||
            outcome === null ||
            typeof outcome.text !== "string"
          ) {
            throw new Error(
              "workflow dispatch returned an invalid outcome (expected { text: string })",
            );
          }
          if (budgetCrossedBySibling && this.budgetError) {
            // This dispatch ignored the budget abort and finished anyway.
            // Its usage is booked above, but the result is not handed to
            // the script: the run is already over budget.
            flushOutput();
            settled = true;
            this.emit(agentFinishedEvent(id, agentUsage, detail));
            throw this.budgetError;
          }
          // Crossing the budget with this agent's own usage aborts
          // in-flight agents but does not invalidate this result.
          const value = resolveAgentOutcomeValue(outcome, agentOpts.schema);
          flushOutput();
          settled = true;
          this.emit(agentFinishedEvent(id, agentUsage, detail));
          return value;
        } catch (error) {
          if (settled) {
            // Already reported (budget-crossed sibling case above).
            throw error;
          }
          // Book usage attached to the rejection. Schema/invalid-outcome
          // errors carry none (their usage was booked on the success
          // path), so this never double-counts.
          const budgetBeforeBooking = this.budgetError;
          bookUsage(error);
          absorbDetail(detail, error);
          if (this.cancelledByUser) {
            flushOutput();
            settled = true;
            this.emit(
              agentFailedEvent(
                id,
                "workflow run cancelled",
                agentUsage,
                detail,
              ),
            );
            throw new WorkflowCancelledError();
          }
          if (budgetBeforeBooking) {
            // A sibling crossed the cap while this dispatch was in
            // flight (its signal was aborted); surface the budget error
            // rather than whatever the abort produced.
            flushOutput();
            settled = true;
            this.emit(
              agentFailedEvent(
                id,
                budgetBeforeBooking.message,
                agentUsage,
                detail,
              ),
            );
            throw budgetBeforeBooking;
          }
          if (
            attempt <= agentOpts.retries &&
            (!this.runAbort.signal.aborted || this.budgetError)
          ) {
            // If this attempt's own failure usage crossed the cap, the
            // assertCanDispatch at the top of the next attempt throws
            // the budget error before dispatching the retry. A run aborted
            // for any other reason (timeout, script settle) never retries.
            continue;
          }
          flushOutput();
          settled = true;
          this.emit(
            agentFailedEvent(id, errorMessage(error), agentUsage, detail),
          );
          throw error instanceof Error ? error : new Error(String(error));
        }
      }
    } catch (error) {
      // assertCanDispatch can throw between retries (budget crossed or
      // cancelled by another agent) after agent_started was emitted.
      if (started && !settled) {
        flushOutput();
        settled = true;
        this.emit(
          agentFailedEvent(id, errorMessage(error), agentUsage, detail),
        );
      }
      throw error;
    } finally {
      if (outputFlushTimer !== undefined) {
        clearTimeout(outputFlushTimer);
      }
      this.releaseBudgetReservation();
      this.semaphore.release();
    }
  }

  // Track every agent() promise so script settle can abort and await
  // dispatches the script launched but never awaited (I21).
  private trackedAgent(prompt: unknown, rawOpts: unknown): Promise<unknown> {
    const promise = this.agent(prompt, rawOpts);
    this.inFlightAgents.add(promise);
    const forget = () => this.inFlightAgents.delete(promise);
    promise.then(forget, forget);
    return promise;
  }

  // parallel/pipeline are implemented in the sandbox bootstrap (their
  // thunks cannot cross threads); phase/log arrive as validated strings.
  private phase(title: string): void {
    this.currentPhase = title;
    if (!this.phases.includes(title) && this.phases.length < MAX_PHASES) {
      this.phases.push(title);
    }
    this.emit({ type: "phase", title, timestamp: Date.now() });
  }

  private log(message: string): void {
    this.emitLog(message);
  }

  private async execute(): Promise<WorkflowRunResult> {
    const opts = this.opts;
    const meta = this.meta;
    const limits = this.limits;

    this.emit({
      type: "run_started",
      runId: this.runId,
      ...(meta ? { meta } : {}),
      timestamp: Date.now(),
    });

    if (this.cancelledByUser) {
      return this.finalize("cancelled", { error: "workflow run cancelled" });
    }

    const scriptBody = stripWorkflowMeta(opts.script);
    const scanError = scanWorkflowScript(scriptBody);
    if (scanError) {
      return this.finalize("failed", {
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
        return this.finalize("failed", {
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
          this.cancelPromise.then(() => ({ kind: "cancelled" as const })),
        ]);
        if (outcome.kind === "cancelled" || this.cancelledByUser) {
          return this.finalize("cancelled", {
            error: "workflow run cancelled",
          });
        }
        if (outcome.kind === "error") {
          return this.finalize("failed", {
            error: `workflow confirm failed: ${errorMessage(outcome.error)}`,
          });
        }
        confirmed = outcome.value;
      } catch (error) {
        return this.finalize("failed", {
          error: `workflow confirm failed: ${errorMessage(error)}`,
        });
      }
      if (!confirmed) {
        return this.finalize("rejected", {
          error: "workflow run rejected at confirmation",
        });
      }
    }

    /* ------------------------------ execute ----------------------------- */

    const scriptPromise = executeWorkflowScript(
      scriptBody,
      {
        agent: (prompt: unknown, rawOpts: unknown) =>
          this.trackedAgent(prompt, rawOpts),
        phase: (title: string) => this.phase(title),
        log: (message: string) => this.log(message),
        argsJson,
        budget: {
          totalUsd: limits.budgetUsd,
          totalTokens: limits.budgetTokens,
          spentUsd: () => this.usage.costUsd,
          spentTokens: () => this.spentTokens(),
        },
      },
      {
        // User cancellation hard-terminates the script worker, including
        // a synchronous infinite loop after an await.
        signal: opts.signal,
        syncTimeoutMs: opts.syncTimeoutMs,
        wallTimeoutMs: opts.wallTimeoutMs,
      },
    );
    // A script timeout/worker death aborts in-flight dispatches so
    // subagents do not keep spending for a run that is already over; the
    // settle handling below does the same for every other outcome.
    scriptPromise.catch((error: unknown) => {
      if (error instanceof WorkflowScriptTimeoutError) {
        this.runAbort.abort(error);
      }
    });

    const outcome = await Promise.race([
      scriptPromise.then(
        (value) => ({ kind: "value" as const, value }),
        (error: unknown) => ({ kind: "error" as const, error }),
      ),
      this.cancelPromise.then(() => ({ kind: "cancelled" as const })),
    ]);

    // The script has settled (returned, threw, timed out) or the user
    // cancelled: abort any dispatch still in flight — including ones the
    // script launched without awaiting — and give them a bounded grace
    // period to settle so their usage/events are booked before finalize
    // instead of being dropped by the finished guard (I21/I22).
    if (!this.runAbort.signal.aborted) {
      this.runAbort.abort(
        new WorkflowCancelledError(
          "workflow script settled; aborting unawaited agent dispatch",
        ),
      );
    }
    if (this.inFlightAgents.size > 0) {
      const settledAll = Promise.allSettled([...this.inFlightAgents]).then(
        () => true,
      );
      let graceTimer: ReturnType<typeof setTimeout> | undefined;
      let inGrace: boolean;
      try {
        inGrace = await Promise.race([
          settledAll,
          new Promise<false>((resolve) => {
            graceTimer = setTimeout(() => resolve(false), SETTLE_GRACE_MS);
          }),
        ]);
      } finally {
        if (graceTimer !== undefined) clearTimeout(graceTimer);
      }
      if (!inGrace) {
        this.emitLog(
          `workflow finalize gave up waiting for ${this.inFlightAgents.size} in-flight agent dispatch(es) after ${SETTLE_GRACE_MS}ms; any later usage from them is not booked`,
        );
      }
    }

    if (outcome.kind === "cancelled" || this.cancelledByUser) {
      return this.finalize("cancelled", { error: "workflow run cancelled" });
    }
    if (outcome.kind === "error") {
      return this.finalize("failed", { error: errorMessage(outcome.error) });
    }
    if (outcome.value === undefined) {
      return this.finalize("completed", { result: undefined });
    }
    const problem = findUnserializable(outcome.value, "result", new Set());
    if (problem) {
      return this.finalize("failed", {
        error: `workflow result is not serializable: ${problem}`,
      });
    }
    return this.finalize("completed", {
      result: JSON.parse(JSON.stringify(outcome.value)) as unknown,
    });
  }

  async run(): Promise<WorkflowRunResult> {
    return this.execute();
  }
}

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
 *   {@link WorkflowBudgetError} without dispatching. Dispatches reserve
 *   budget up front (see the reservation gate) so concurrency cannot
 *   multiply overspend: at most one agent beyond the reserved estimate
 *   can cross the cap.
 * - When the script settles (returns, throws, times out or is
 *   cancelled) any dispatch it did not await is aborted and awaited
 *   briefly so its usage is booked instead of silently dropped.
 * - `parallel` item failures and `pipeline` stage failures yield `null`
 *   for that item (and a log event), except cancellation, which throws.
 * - Never rejects for script/host-runtime failures — those are reported
 *   via `status`/`error`. It only throws on programmer error (missing
 *   script/dispatch).
 */
export async function runWorkflow(
  opts: RunWorkflowOptions,
): Promise<WorkflowRunResult> {
  return new WorkflowRun(opts).run();
}
