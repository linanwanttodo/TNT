import * as path from "path";

import { hasConfigDefinedGitCommand } from "./bashCommandRule";
import { isDestructiveCall } from "./destructiveCommands";
import {
  defaultWorkspaceBoundary,
  type WorkspaceBoundary,
} from "./workspacePath";

// An approval that is kept for the session sits between "once" and "always":
// the human answers once and the same call is not asked again, but nothing
// is written to settings and a new session starts clean. The scope is the
// session id, so a resumed or second session cannot inherit a grant it was
// never shown. The store is an instance: each engine/session owns one, so
// GUI tabs cannot share a bucket through module state.
const MAX_SESSIONS = 20;
const MAX_KEYS_PER_SESSION = 500;
const MAX_FULL_ACCESS_SESSIONS = 20;

const FILE_SCOPED_TOOLS = new Set([
  "Edit",
  "MultiEdit",
  "Write",
  "Delete",
  "NotebookEdit",
]);

export interface SessionApprovalStoreOptions {
  /** Supplies the current session id when a call does not name one. */
  sessionIdProvider?: () => string;
  boundary?: WorkspaceBoundary;
}

export class SessionApprovalStore {
  private readonly approvals = new Map<string, Set<string>>();
  private readonly fullAccessSessions = new Set<string>();
  private readonly sessionIdProvider: () => string;
  readonly boundary: WorkspaceBoundary;

  constructor(options: SessionApprovalStoreOptions = {}) {
    this.sessionIdProvider = options.sessionIdProvider ?? (() => "default");
    this.boundary = options.boundary ?? defaultWorkspaceBoundary;
  }

  private session(sessionId?: string): string {
    return sessionId ?? this.sessionIdProvider();
  }

  /**
   * What a "don't ask again this session" answer actually covers, or
   * nothing when the call is not safe to repeat: a Bash grant covers this
   * exact command line, a write grant covers this exact file for this
   * exact tool, and an MCP tool is never cached because its arguments can
   * name anything and the server is not ours to reason about.
   */
  key(toolName: string, toolArgs: unknown): string | undefined {
    if (toolName.startsWith("mcp__")) return undefined;

    const args =
      typeof toolArgs === "object" && toolArgs !== null
        ? (toolArgs as Record<string, unknown>)
        : {};

    // A destructive command is never held for the session. "Don't ask
    // again" is a scope for the call the user read, and this call destroys
    // history or a working tree; it has to be read again next time.
    if (isDestructiveCall(toolName, args, this.boundary)) return undefined;

    // A config-defined git call is never held either: the same line can expand
    // differently after an alias edit inside the session, so the approval the
    // human gave for one expansion must not answer for the next.
    if (toolName === "Bash" && hasConfigDefinedGitCommand(args.command)) {
      return undefined;
    }

    if (toolName === "Bash") {
      const command = typeof args.command === "string" ? args.command : "";
      if (command.trim() === "") return undefined;
      // One line, whitespace folded: the same command written with
      // different spacing is the same permission, and a chain is never
      // reduced to its first command. The cwd rides in the key because a
      // relative path in the line resolves differently per directory.
      return `Bash(${this.boundary.root()}::${command.replace(/\s+/g, " ").trim()})`;
    }

    if (FILE_SCOPED_TOOLS.has(toolName)) {
      const target =
        typeof args.filepath === "string"
          ? args.filepath
          : typeof args.file_path === "string"
            ? args.file_path
            : "";
      if (target.trim() === "") return undefined;
      return `${toolName}(${path.resolve(this.boundary.root(), target)})`;
    }

    return undefined;
  }

  remember(
    toolName: string,
    toolArgs: unknown,
    sessionId?: string,
  ): string | undefined {
    const key = this.key(toolName, toolArgs);
    if (!key) return undefined;

    const session = this.session(sessionId);
    let stored = this.approvals.get(session);
    if (!stored) {
      stored = new Set<string>();
      this.approvals.set(session, stored);
      if (this.approvals.size > MAX_SESSIONS) {
        const oldest = this.approvals.keys().next().value;
        if (oldest !== undefined && oldest !== session) {
          this.approvals.delete(oldest);
        }
      }
    }
    if (stored.size >= MAX_KEYS_PER_SESSION) stored.clear();
    stored.add(key);
    this.approvals.delete(session);
    this.approvals.set(session, stored);
    return key;
  }

  has(toolName: string, toolArgs: unknown, sessionId?: string): boolean {
    const key = this.key(toolName, toolArgs);
    if (!key) return false;
    return this.approvals.get(this.session(sessionId))?.has(key) === true;
  }

  keys(sessionId?: string): string[] {
    return [...(this.approvals.get(this.session(sessionId)) ?? [])];
  }

  /**
   * Grant full access to a session: ordinary permission asks stop
   * prompting, without changing the mode for the process or any other
   * session. Memory-only, bounded oldest-first eviction.
   */
  grantFullAccess(sessionId?: string): void {
    const session = this.session(sessionId);
    this.fullAccessSessions.delete(session);
    this.fullAccessSessions.add(session);
    if (this.fullAccessSessions.size > MAX_FULL_ACCESS_SESSIONS) {
      const oldest = this.fullAccessSessions.values().next().value;
      if (oldest !== undefined && oldest !== session) {
        this.fullAccessSessions.delete(oldest);
      }
    }
  }

  hasFullAccess(sessionId?: string): boolean {
    return this.fullAccessSessions.has(this.session(sessionId));
  }

  clearFullAccess(sessionId?: string): void {
    if (sessionId === undefined) this.fullAccessSessions.clear();
    else this.fullAccessSessions.delete(sessionId);
  }

  /** Drop one session's approvals and full-access grant, or the store. */
  clear(sessionId?: string): void {
    if (sessionId === undefined) {
      this.approvals.clear();
      this.fullAccessSessions.clear();
      return;
    }
    this.approvals.delete(sessionId);
    this.fullAccessSessions.delete(sessionId);
  }
}

/**
 * Process-wide store for hosts that run one session per process. The CLI
 * configures its session-id provider at startup; engine instances hold
 * their own store.
 */
export const defaultSessionApprovalStore = new SessionApprovalStore();

export function sessionApprovalKey(
  toolName: string,
  toolArgs: unknown,
): string | undefined {
  return defaultSessionApprovalStore.key(toolName, toolArgs);
}

export function rememberSessionApproval(
  toolName: string,
  toolArgs: unknown,
): string | undefined {
  return defaultSessionApprovalStore.remember(toolName, toolArgs);
}

export function hasSessionApproval(
  toolName: string,
  toolArgs: unknown,
): boolean {
  return defaultSessionApprovalStore.has(toolName, toolArgs);
}

export function sessionApprovalKeys(): string[] {
  return defaultSessionApprovalStore.keys();
}

export function grantSessionFullAccess(sessionId?: string): void {
  defaultSessionApprovalStore.grantFullAccess(sessionId);
}

export function hasSessionFullAccess(sessionId?: string): boolean {
  return defaultSessionApprovalStore.hasFullAccess(sessionId);
}

export function clearSessionFullAccess(sessionId?: string): void {
  defaultSessionApprovalStore.clearFullAccess(sessionId);
}

export function clearSessionApprovals(sessionId?: string): void {
  defaultSessionApprovalStore.clear(sessionId);
}
