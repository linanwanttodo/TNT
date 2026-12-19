/**
 * Dynamic workflow runtime: public contract between the sandboxed
 * orchestration script and the host (CLI / GUI / independent agent window).
 *
 * The script is a plain async function body. It can only reach the injected
 * globals `agent / parallel / pipeline / phase / log / args / budget`;
 * every side effect goes through the host-provided {@link WorkflowDispatch},
 * i.e. through the host's subagent executor and permission engine. The
 * script itself holds no fs / network / shell capability.
 *
 * Nested workflows are impossible at the runtime level: there is no
 * workflow API inside the sandbox. The host MUST additionally remove the
 * Workflow tool from every subagent's toolset, so a dispatched agent cannot
 * start a workflow of its own; depth is expressed by script structure
 * (parallel / pipeline), not by recursion.
 */

/** Static declaration a script may export as `export const meta = {...}`. */
export interface WorkflowMeta {
  name: string;
  description?: string;
  /** Phase titles the script intends to visit, for confirm cards / timelines. */
  phases?: string[];
}

/** One subagent dispatch requested by `agent()` inside the script. */
export interface WorkflowAgentRequest {
  prompt: string;
  agentType?: string;
  model?: string;
  label?: string;
  /** Phase captured at `agent()` call time (or `opts.phase` override). */
  phase?: string;
  /** JSON Schema (subset) the outcome must satisfy; see schema.ts. */
  schema?: unknown;
  isolation?: string;
  /** 1-based attempt number; increments on retry. */
  attempt: number;
}

export interface WorkflowAgentUsage {
  promptTokens?: number;
  completionTokens?: number;
  costUsd?: number;
}

/** One tool call a dispatched agent made, as reported by the host. */
export interface WorkflowToolCallInfo {
  /** Host tool-call id; hosts without one synthesize a stable local id. */
  id: string;
  name: string;
  status: "running" | "completed" | "failed";
}

/**
 * Live progress a host dispatch may report while an agent runs, through
 * the `report` callback handed to {@link WorkflowDispatch}. Every field
 * is optional and only present when the host actually knows it: the
 * runtime never invents a model, tool call, output, or session. There
 * is deliberately no live `usage` here — neither host learns token
 * counts before the agent settles, so usage stays on the finished /
 * failed event instead of being estimated mid-flight.
 */
export interface WorkflowAgentProgress {
  /** Child session id, once the host has created one. */
  sessionId?: string;
  /**
   * True only when `sessionId` names a persisted session a surface can
   * reopen. An ephemeral in-memory session id is reported without this
   * flag so surfaces do not offer an "open session" action that fails.
   */
  sessionOpenable?: boolean;
  /** Resolved model the agent actually runs on (not the script's ask). */
  model?: string;
  /** A tool call that started or settled since the last report. */
  toolCall?: WorkflowToolCallInfo;
  /** New assistant output text since the last report (a delta). */
  outputDelta?: string;
}

export type WorkflowProgressReporter = (
  progress: WorkflowAgentProgress,
) => void;

/** What the host dispatch returns for one attempt. */
export interface WorkflowAgentOutcome {
  text: string;
  /** Pre-parsed structured result; preferred over parsing `text` as JSON. */
  structured?: unknown;
  sessionId?: string;
  /** See {@link WorkflowAgentProgress.sessionOpenable}. */
  sessionOpenable?: boolean;
  /** Resolved model the agent ran on, when the host knows it. */
  model?: string;
  /** Tool calls the agent made, when the host tracked them. */
  toolCalls?: WorkflowToolCallInfo[];
  usage?: WorkflowAgentUsage;
}

/**
 * Host port: run one subagent to completion. `signal` aborts when the run
 * is cancelled or the budget cap is hit; hosts should stop the subagent
 * promptly when it fires. Rejecting marks the attempt failed (retryable
 * when the script asked for `retries`). A rejection may carry a `usage`
 * property ({@link WorkflowAgentUsage}); the runtime books it against the
 * budget exactly like success usage, because a failed agent still spent.
 * It may likewise carry `sessionId` / `sessionOpenable` / `model` /
 * `toolCalls`, which land on the `agent_failed` event. `report` is the
 * live-progress channel ({@link WorkflowAgentProgress}); calling it is
 * optional, and reports after the attempt settles are dropped.
 */
export type WorkflowDispatch = (
  req: WorkflowAgentRequest,
  signal: AbortSignal,
  report: WorkflowProgressReporter,
) => Promise<WorkflowAgentOutcome>;

export interface WorkflowLimits {
  /** Max simultaneous dispatches. Default 8. */
  concurrency?: number;
  /** Max `agent()` calls accepted per run. Default 200. */
  maxAgents?: number;
  /** USD cap; once cumulative cost reaches it, in-flight agents are
   * aborted and later `agent()` calls throw a budget error. */
  budgetUsd?: number;
  /** Token cap (prompt + completion), same semantics as `budgetUsd`. */
  budgetTokens?: number;
}

export type WorkflowRunStatus =
  "completed" | "cancelled" | "failed" | "rejected";

/**
 * Timeline events. Every event is delivered to `onEvent` and to the ledger
 * (with `runId` attached there), including `run_started` / `run_finished`.
 */
export type WorkflowEvent =
  | {
      type: "run_started";
      runId: string;
      meta?: WorkflowMeta;
      timestamp: number;
    }
  | { type: "phase"; title: string; timestamp: number }
  | { type: "log"; message: string; timestamp: number }
  | {
      type: "agent_started";
      id: string;
      label?: string;
      phase?: string;
      agentType?: string;
      model?: string;
      timestamp: number;
    }
  | {
      /**
       * Live progress from the host dispatch. Structural fields (model,
       * session, tool calls) are also written to the ledger; `outputDelta`
       * is live-only and stripped before the ledger append — the child
       * session transcript is the durable output record, and a token-by-
       * token JSONL would dwarf every other event. Surfaces derive
       * "idle" from the newest agent event timestamp; there is no
       * separate heartbeat, so a silent agent honestly looks idle.
       */
      type: "agent_progress";
      id: string;
      sessionId?: string;
      sessionOpenable?: boolean;
      model?: string;
      toolCall?: WorkflowToolCallInfo;
      outputDelta?: string;
      timestamp: number;
    }
  | {
      type: "agent_finished";
      id: string;
      usage?: WorkflowAgentUsage;
      sessionId?: string;
      sessionOpenable?: boolean;
      model?: string;
      toolCalls?: WorkflowToolCallInfo[];
      timestamp: number;
    }
  | {
      type: "agent_failed";
      id: string;
      error: string;
      /** Usage booked for this agent across attempts, when reported. */
      usage?: WorkflowAgentUsage;
      sessionId?: string;
      sessionOpenable?: boolean;
      model?: string;
      toolCalls?: WorkflowToolCallInfo[];
      timestamp: number;
    }
  | { type: "run_finished"; status: WorkflowRunStatus; timestamp: number };

/** What the host shows on a confirm card before the run starts. */
export interface WorkflowPlan {
  meta?: WorkflowMeta;
  limits: Required<Pick<WorkflowLimits, "concurrency" | "maxAgents">> &
    WorkflowLimits;
  /** Script source, truncated for display. */
  scriptPreview: string;
}

export interface RunWorkflowOptions {
  /** Async function body; may use top-level `await` / `return` and an
   * `export const meta = {...}` declaration (stripped before execution). */
  script: string;
  /** JSON-serializable value exposed to the script as `args`. */
  args?: unknown;
  /** Overrides meta parsed from the script. */
  meta?: WorkflowMeta;
  limits?: WorkflowLimits;
  /** Aborting cancels the run: in-flight dispatch signals abort, queued
   * agents never start, the script worker is hard-terminated (even in a
   * synchronous infinite loop), status becomes "cancelled". */
  signal?: AbortSignal;
  /**
   * Max time the script may block its worker thread without yielding
   * (synchronous loop) before it is hard-terminated. Default 30s.
   * Time spent awaiting `agent()` does not count.
   */
  syncTimeoutMs?: number;
  /** Optional overall wall-clock cap for the script execution. */
  wallTimeoutMs?: number;
  dispatch: WorkflowDispatch;
  onEvent?: (e: WorkflowEvent) => void;
  /** Append-only event sink (see createJsonlLedger). Append errors are
   * swallowed and never affect the run. */
  ledger?: {
    append: (e: WorkflowEvent & { runId: string }) => void | Promise<void>;
  };
  /**
   * Confirmation gate. When provided, it is called with the plan before
   * any dispatch; returning false rejects the run (status "rejected",
   * zero dispatches). When omitted the run starts immediately — the host
   * owns the confirmation policy.
   */
  confirm?: (plan: WorkflowPlan) => Promise<boolean>;
  runId?: string;
}

export interface WorkflowRunResult {
  runId: string;
  status: WorkflowRunStatus;
  /** Script return value (JSON-serializable), only on "completed". */
  result?: unknown;
  error?: string;
  /** `agent()` calls that actually began dispatching (retries count once). */
  agentsStarted: number;
  usage: { promptTokens: number; completionTokens: number; costUsd: number };
  /** Phase titles in first-visit order. */
  phases: string[];
  logs: string[];
}

/** Options accepted by `agent(prompt, opts)` inside the script. */
export interface WorkflowAgentOptions {
  agentType?: string;
  model?: string;
  label?: string;
  phase?: string;
  schema?: unknown;
  isolation?: string;
  /** Retry failed attempts (dispatch error or schema mismatch). Default 0, max 3. */
  retries?: number;
}
