import { currentEngineConversationId } from "../engine/context.js";
import { EventEmitter } from "events";

import { recordPermissionDecision } from "./auditLog";
import type {
  PermissionDecision,
  PermissionRequestResult,
  ToolCallRequest,
} from "./types.js";

export type { PermissionRequestResult };

export const DEFAULT_PERMISSION_TIMEOUT_MS = 5 * 60_000;

export interface PermissionRequestOptions {
  timeoutMs?: number;
  /** Aborting settles the prompt as a refusal and notifies the surface. */
  signal?: AbortSignal;
}

export interface ToolPermissionManagerOptions {
  /** Resolves the session id written to the audit trail for each decision. */
  sessionIdProvider?: () => string;
  /** Set false to hold a manager that should not write an audit trail. */
  audit?: boolean;
}

interface PendingRequest {
  toolCall: ToolCallRequest;
  resolve: (result: PermissionRequestResult) => void;
  timer?: ReturnType<typeof setTimeout>;
  detachAbort?: () => void;
}

/**
 * The prompt registry: one instance per engine/session. A request is a
 * promise the surface answers through approve/reject; timeout and abort
 * settle it as a refusal exactly once and emit `permissionResponse` so
 * the surface can take the prompt down — a lost prompt can never leave
 * the engine waiting, and a cancelled turn never waits out the timeout.
 */
export class ToolPermissionManager extends EventEmitter {
  private pendingRequests = new Map<string, PendingRequest>();
  private requestCounter = 0;
  private sessionIdProvider: () => string;
  private readonly auditEnabled: boolean;

  constructor(options: ToolPermissionManagerOptions = {}) {
    super();
    this.sessionIdProvider = options.sessionIdProvider ?? (() => "default");
    this.auditEnabled = options.audit !== false;
  }

  /** Rebind the session lookup (the CLI binds its session singleton lazily). */
  setSessionIdProvider(provider?: () => string): void {
    this.sessionIdProvider = provider ?? (() => "default");
  }

  private recordAudit(
    toolCall: ToolCallRequest,
    decision: "approved" | "denied" | "timed_out",
    remember = false,
  ): void {
    if (!this.auditEnabled) return;
    let sessionId = "default";
    try {
      sessionId = this.sessionIdProvider() || "default";
    } catch {
      sessionId = "default";
    }
    recordPermissionDecision({
      sessionId,
      toolName: toolCall.name,
      decision,
      source: "manual",
      ...(remember ? { remember: true } : {}),
      toolArgs: toolCall.arguments,
    });
  }

  async requestPermission(
    toolCall: ToolCallRequest,
    timeoutMs: number = DEFAULT_PERMISSION_TIMEOUT_MS,
    options: PermissionRequestOptions = {},
  ): Promise<PermissionRequestResult> {
    const effectiveTimeout = options.timeoutMs ?? timeoutMs;
    const requestId = `tool-request-${++this.requestCounter}`;

    if (options.signal?.aborted) {
      return { approved: false, aborted: true };
    }

    return new Promise<PermissionRequestResult>((resolve) => {
      const settle = (result: PermissionRequestResult): boolean => {
        const pending = this.pendingRequests.get(requestId);
        if (!pending) return false;
        this.pendingRequests.delete(requestId);
        if (pending.timer) clearTimeout(pending.timer);
        pending.detachAbort?.();
        if (result.timedOut) {
          this.recordAudit(pending.toolCall, "timed_out");
        }
        resolve(result);
        this.emit("permissionResponse", { requestId, ...result });
        return true;
      };

      let timer: ReturnType<typeof setTimeout> | undefined;
      if (effectiveTimeout > 0) {
        timer = setTimeout(() => {
          settle({ approved: false, timedOut: true });
        }, effectiveTimeout);
        timer.unref?.();
      }

      let detachAbort: (() => void) | undefined;
      if (options.signal) {
        const onAbort = () => settle({ approved: false, aborted: true });
        options.signal.addEventListener("abort", onAbort, { once: true });
        detachAbort = () =>
          options.signal?.removeEventListener("abort", onAbort);
      }

      this.pendingRequests.set(requestId, {
        toolCall,
        resolve,
        timer,
        detachAbort,
      });

      this.emit("permissionRequested", { requestId, toolCall });
    });
  }

  /**
   * Answer a pending request with the unified decision vocabulary.
   * `remember` is the legacy spelling: true means session scope unless a
   * decision says otherwise.
   */
  answerRequest(requestId: string, decision: PermissionDecision): boolean {
    const pending = this.pendingRequests.get(requestId);
    if (!pending) {
      this.emit("permissionResponse", {
        requestId,
        approved:
          decision === "once" ||
          decision === "session" ||
          decision === "always",
        decision,
      });
      return false;
    }
    const approved =
      decision === "once" || decision === "session" || decision === "always";
    this.pendingRequests.delete(requestId);
    if (pending.timer) clearTimeout(pending.timer);
    pending.detachAbort?.();
    const result: PermissionRequestResult = {
      approved,
      decision,
      remember: decision === "session" || decision === "always",
      stopStream: decision === "denyStop",
    };
    this.recordAudit(
      pending.toolCall,
      approved ? "approved" : "denied",
      result.remember === true,
    );
    pending.resolve(result);
    this.emit("permissionResponse", { requestId, ...result });
    return true;
  }

  approveRequest(requestId: string, remember = false): boolean {
    return this.answerRequest(requestId, remember ? "session" : "once");
  }

  rejectRequest(requestId: string, stopStream = false): boolean {
    return this.answerRequest(requestId, stopStream ? "denyStop" : "deny");
  }

  /** Settle every pending prompt as a refusal (turn/session teardown). */
  cancelAll(reason: "aborted" | "timedOut" = "aborted"): number {
    let settled = 0;
    for (const [requestId, pending] of [...this.pendingRequests]) {
      this.pendingRequests.delete(requestId);
      if (pending.timer) clearTimeout(pending.timer);
      pending.detachAbort?.();
      const result: PermissionRequestResult =
        reason === "aborted"
          ? { approved: false, aborted: true }
          : { approved: false, timedOut: true };
      if (reason === "timedOut") {
        this.recordAudit(pending.toolCall, "timed_out");
      }
      pending.resolve(result);
      this.emit("permissionResponse", { requestId, ...result });
      settled += 1;
    }
    return settled;
  }

  getPendingRequest(requestId: string) {
    return this.pendingRequests.get(requestId);
  }

  getPendingRequestIds(): string[] {
    return Array.from(this.pendingRequests.keys());
  }

  getPendingRequests() {
    return Array.from(this.pendingRequests.entries()).map(
      ([requestId, request]) => ({
        requestId,
        toolCall: request.toolCall,
      }),
    );
  }
}

/**
 * Process-wide manager for hosts that run one session per process and
 * have not adopted an engine instance yet. New code holds its own.
 */
export const toolPermissionManager = new ToolPermissionManager();
toolPermissionManager.setSessionIdProvider(() => {
  try {
    return currentEngineConversationId();
  } catch {
    return "default";
  }
});
