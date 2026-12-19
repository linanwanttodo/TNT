/**
 * External-kernel meeting member: one member, one locked kernel, one
 * persistent agent session across rounds.
 *
 * Body/process split, enforced here at the protocol boundary:
 * `agent_message_chunk` text is the conclusion body that syncs to the
 * room; thoughts, tool calls, plans and command output go to the
 * member's process log only and never enter another member's context.
 *
 * File access the agent asks the host for is scope-gated to the member's
 * worktree (or the shared workspace when isolation is off). Permission
 * questions are forwarded to the host surface; with no surface able to
 * answer, the request is denied explicitly, never auto-approved.
 */

import fs from "fs";

import type {
  MeetingMember,
  MemberRunContext,
  MemberRunResult,
  MemberRunner,
} from "../types.js";
import {
  AcpClient,
  AcpRpcError,
  JSON_RPC_INVALID_PARAMS,
  JSON_RPC_METHOD_NOT_FOUND,
  JSON_RPC_PERMISSION_DENIED,
} from "./acpClient.js";
import type { KernelConfig } from "./kernels.js";
import { assertPathInScope, ScopeViolation } from "./scope.js";

export interface AcpMemberOptions {
  kernel: KernelConfig;
  /** Directory the agent session runs in (member worktree when isolated). */
  cwd: string;
  /** Root file access is gated to. Defaults to cwd. */
  scopeRoot?: string;
  initializeTimeoutMs?: number;
  /** Test seam: replace process spawning. */
  createClient?: (
    options: ConstructorParameters<typeof AcpClient>[0],
  ) => AcpClient;
}

interface SessionUpdate {
  sessionUpdate?: string;
  content?: { type?: string; text?: string };
  title?: string;
  status?: string;
  toolCallId?: string;
  entries?: unknown;
  [key: string]: unknown;
}

const MAX_PROCESS_LOG_CHARS = 32 * 1024;

export class AcpMemberSession {
  private client: AcpClient | undefined;
  private sessionId: string | undefined;
  private connecting: Promise<void> | undefined;
  private authMethods: string[] = [];
  // Per-run collectors, reset at the start of each prompt.
  private bodyParts: string[] = [];
  private processParts: string[] = [];
  private activeContext: MemberRunContext | undefined;
  private activeSignal: AbortSignal | undefined;

  constructor(private readonly options: AcpMemberOptions) {}

  get kernelId(): string {
    return this.options.kernel.id;
  }

  get currentSessionId(): string | undefined {
    return this.sessionId;
  }

  dispose(): void {
    this.client?.dispose();
    this.client = undefined;
    this.sessionId = undefined;
    this.connecting = undefined;
  }

  private async ensureSession(): Promise<AcpClient> {
    if (this.client?.isRunning && this.sessionId) return this.client;
    if (!this.connecting) {
      this.connecting = this.connect().catch((error) => {
        this.connecting = undefined;
        this.dispose();
        throw error;
      });
    }
    await this.connecting;
    return this.client!;
  }

  private async connect(): Promise<void> {
    const { kernel, cwd } = this.options;
    const create = this.options.createClient ?? ((opts) => new AcpClient(opts));
    const client = create({
      command: kernel.command,
      args: kernel.args,
      env: kernel.env,
      cwd,
      initializeTimeoutMs: this.options.initializeTimeoutMs,
      onNotification: (method, params) => this.onNotification(method, params),
      onRequest: (method, params) => this.onRequest(method, params),
    });
    this.client = client;
    let initialized: Record<string, unknown>;
    try {
      initialized = await client.connect();
    } catch (error) {
      throw new Error(
        `External member kernel "${kernel.name}" (${kernel.id}) failed to start: ${error instanceof Error ? error.message : String(error)}`,
      );
    }
    const auth = initialized.authMethods;
    this.authMethods = Array.isArray(auth)
      ? auth
          .map((method) =>
            method && typeof method === "object"
              ? String(
                  (method as { name?: unknown }).name ??
                    (method as { id?: unknown }).id ??
                    "",
                )
              : "",
          )
          .filter(Boolean)
      : [];
    try {
      const session = (await client.request("session/new", {
        cwd,
        mcpServers: [],
      })) as { sessionId?: string };
      if (!session?.sessionId) {
        throw new Error("agent did not return a session id");
      }
      this.sessionId = session.sessionId;
    } catch (error) {
      const authHint = this.authMethods.length
        ? ` The agent offers authentication (${this.authMethods.join(", ")}); log in with the agent's own tooling first, meeting members do not collect credentials.`
        : "";
      throw new Error(
        `External member kernel "${kernel.name}" (${kernel.id}) could not open a session: ${error instanceof Error ? error.message : String(error)}.${authHint}`,
      );
    }
  }

  private onNotification(method: string, params: unknown): void {
    if (method !== "session/update") return;
    const update = (params as { update?: SessionUpdate })?.update;
    if (!update?.sessionUpdate) return;
    switch (update.sessionUpdate) {
      case "agent_message_chunk":
        if (update.content?.type === "text" && update.content.text) {
          this.bodyParts.push(update.content.text);
        }
        break;
      case "agent_thought_chunk":
        if (update.content?.text) {
          this.processParts.push(`[thought] ${update.content.text}`);
        }
        break;
      case "tool_call":
      case "tool_call_update":
        this.processParts.push(
          `[tool] ${update.title ?? update.toolCallId ?? "tool"} ${update.status ?? ""}`.trim(),
        );
        break;
      case "plan":
        this.processParts.push("[plan updated]");
        break;
      default:
        this.processParts.push(`[${update.sessionUpdate}]`);
    }
  }

  private async onRequest(method: string, params: unknown): Promise<unknown> {
    const scopeRoot = this.options.scopeRoot ?? this.options.cwd;
    const record = (params ?? {}) as Record<string, unknown>;
    switch (method) {
      case "fs/read_text_file": {
        const filePath = this.scopedPath(scopeRoot, record.path, false);
        const content = fs.readFileSync(filePath, "utf8");
        const line = typeof record.line === "number" ? record.line : undefined;
        const limit =
          typeof record.limit === "number" ? record.limit : undefined;
        if (line === undefined && limit === undefined) return { content };
        const lines = content.split("\n");
        const start = Math.max(0, (line ?? 1) - 1);
        return {
          content: lines
            .slice(start, limit === undefined ? undefined : start + limit)
            .join("\n"),
        };
      }
      case "fs/write_text_file": {
        const filePath = this.scopedPath(scopeRoot, record.path, true);
        if (typeof record.content !== "string") {
          throw new AcpRpcError(
            "fs/write_text_file needs string content.",
            JSON_RPC_INVALID_PARAMS,
          );
        }
        fs.mkdirSync(fs.realpathSync(scopeRoot), { recursive: true });
        const parent = filePath.slice(0, filePath.lastIndexOf("/"));
        if (parent) fs.mkdirSync(parent, { recursive: true });
        fs.writeFileSync(filePath, record.content);
        this.processParts.push(`[fs] wrote ${String(record.path)}`);
        return null;
      }
      case "session/request_permission": {
        const toolCall = (record.toolCall ?? {}) as Record<string, unknown>;
        const rawOptions = Array.isArray(record.options) ? record.options : [];
        const options = rawOptions
          .map((option) => {
            const entry = (option ?? {}) as Record<string, unknown>;
            return {
              id: String(entry.optionId ?? ""),
              label: String(entry.name ?? entry.optionId ?? ""),
              kind: typeof entry.kind === "string" ? entry.kind : undefined,
            };
          })
          .filter((option) => option.id);
        if (!this.activeContext) {
          return { outcome: { outcome: "cancelled" } };
        }
        const chosen = await this.activeContext.requestPermission({
          title: `External member ${this.options.kernel.name} asks permission`,
          detail: String(toolCall.title ?? toolCall.kind ?? "tool call"),
          options,
        });
        if (!chosen || this.activeSignal?.aborted) {
          this.processParts.push("[permission] denied by host");
          return { outcome: { outcome: "cancelled" } };
        }
        this.processParts.push(`[permission] host chose ${chosen}`);
        return { outcome: { outcome: "selected", optionId: chosen } };
      }
      default:
        throw new AcpRpcError(
          `Meeting host does not serve ${method} (terminals are not offered to meeting members).`,
          JSON_RPC_METHOD_NOT_FOUND,
        );
    }
  }

  private scopedPath(root: string, rawPath: unknown, write: boolean): string {
    if (typeof rawPath !== "string" || !rawPath) {
      throw new AcpRpcError(
        "A file path is required.",
        JSON_RPC_INVALID_PARAMS,
      );
    }
    try {
      return assertPathInScope(root, rawPath, { write });
    } catch (error) {
      if (error instanceof ScopeViolation) {
        this.processParts.push(`[scope] refused ${rawPath}: ${error.message}`);
        throw new AcpRpcError(error.message, JSON_RPC_PERMISSION_DENIED);
      }
      throw error;
    }
  }

  /** Run one round prompt on the locked session. */
  async run(
    member: MeetingMember,
    prompt: string,
    signal: AbortSignal,
    context?: MemberRunContext,
  ): Promise<MemberRunResult> {
    if (member.kernelId && member.kernelId !== this.options.kernel.id) {
      throw new Error(
        `Member ${member.name} is locked to kernel "${member.kernelId}" and cannot run on "${this.options.kernel.id}".`,
      );
    }
    if (signal.aborted) {
      throw new Error(`meeting member ${member.name} stopped before starting`);
    }
    const client = await this.ensureSession();
    this.bodyParts = [];
    this.processParts = [];
    this.activeContext = context;
    this.activeSignal = signal;
    const onAbort = () => {
      client.notify("session/cancel", { sessionId: this.sessionId });
      // Give the agent a moment to wind down, then cut the process so a
      // member that ignores cancel cannot hold the room open. The next
      // round reconnects a fresh session.
      setTimeout(() => this.dispose(), 1500).unref?.();
    };
    signal.addEventListener("abort", onAbort, { once: true });
    try {
      const result = (await client.request(
        "session/prompt",
        {
          sessionId: this.sessionId,
          prompt: [{ type: "text", text: prompt }],
        },
        0, // A round may legitimately run long; abort is the stop chain.
      )) as {
        stopReason?: string;
        usage?: {
          totalTokens?: number;
          inputTokens?: number;
          outputTokens?: number;
        };
      };
      if (signal.aborted) {
        throw new Error(`meeting member ${member.name} stopped`);
      }
      const body = this.bodyParts.join("").trim();
      if (!body) {
        throw new Error(
          `External member ${member.name} (${this.options.kernel.name}) returned no conclusion body (stop reason: ${result?.stopReason ?? "unknown"}). Nothing was synced to the room.`,
        );
      }
      const tokens =
        result?.usage?.totalTokens ??
        ((result?.usage?.inputTokens ?? 0) +
          (result?.usage?.outputTokens ?? 0) ||
          undefined);
      const processLog = this.processParts.join("\n");
      return {
        body,
        sessionId: this.sessionId,
        usage: tokens ? { tokens } : undefined,
        processLog:
          processLog.length > MAX_PROCESS_LOG_CHARS
            ? processLog.slice(-MAX_PROCESS_LOG_CHARS)
            : processLog || undefined,
      };
    } catch (error) {
      if (signal.aborted) {
        throw new Error(`meeting member ${member.name} stopped`);
      }
      // A dead session must not be reused next round.
      if (!client.isRunning) this.dispose();
      throw error instanceof Error &&
        error.message.includes(this.options.kernel.name)
        ? error
        : new Error(
            `External member ${member.name} (${this.options.kernel.name}) failed: ${error instanceof Error ? error.message : String(error)}`,
          );
    } finally {
      signal.removeEventListener("abort", onAbort);
      this.activeContext = undefined;
      this.activeSignal = undefined;
    }
  }
}

/** Adapt a persistent external session to the room's MemberRunner. */
export function createAcpMemberRunner(session: AcpMemberSession): MemberRunner {
  return (member, prompt, signal, context) =>
    session.run(member, prompt, signal, context);
}
