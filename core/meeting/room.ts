import {
  capBody,
  parseMentions,
  type MeetingBoard,
  type MeetingBudget,
  type MeetingEvent,
  type MeetingMember,
  type MeetingMessage,
  type MeetingPermissionRequest,
  type MeetingPhase,
  type MeetingSnapshot,
  type MemberRunner,
} from "./types.js";

export interface MeetingRoomOptions {
  topic: string;
  members: Array<{
    id: string;
    name: string;
    role: string;
    kind?: MeetingMember["kind"];
    kernelId?: string;
    kernelName?: string;
    worktreePath?: string;
    branch?: string;
  }>;
  runner: MemberRunner;
  maxRounds?: number;
  maxUsd?: number;
  maxTokens?: number;
  now?: () => number;
}

let seq = 0;
const nextId = (prefix: string) => `${prefix}-${++seq}`;

/**
 * Meeting room engine: round scheduling, body-only sync, board, budget
 * and stop chain. Surface-agnostic; hosts inject a MemberRunner and
 * render snapshots/events.
 *
 * Round flow: broadcast (host topic or instruction) -> members work in
 * parallel -> report bodies land in the room -> optional cross-review
 * round -> summary. The host can interject at any time; @mentions in a
 * host message target only those members, no mention means everyone.
 */
/** Characters of meeting transcript a member receives in one context. */
export const MEETING_CONTEXT_CHARS = 24_000;
/** A single message body is clipped to this length in the shared transcript. */
export const MEETING_CONTEXT_MESSAGE_CHARS = 4_000;

export class MeetingRoom {
  private readonly runner: MemberRunner;
  private readonly now: () => number;
  private readonly listeners = new Set<(event: MeetingEvent) => void>();
  private readonly controllers = new Map<string, AbortController>();
  /** Process logs by member id. Deliberately outside the synced state. */
  private readonly processLogs = new Map<string, string>();
  private readonly pendingPermissions = new Map<
    string,
    {
      request: MeetingPermissionRequest;
      resolve: (optionId: string | null) => void;
    }
  >();

  private phase: MeetingPhase = "idle";
  private round = 0;
  private readonly members: MeetingMember[];
  private readonly messages: MeetingMessage[] = [];
  private readonly board: MeetingBoard;
  private readonly budget: MeetingBudget;
  private stopped = false;

  constructor(private readonly options: MeetingRoomOptions) {
    if (options.members.length === 0) {
      throw new Error("A meeting needs at least one member");
    }
    this.runner = options.runner;
    this.now = options.now ?? Date.now;
    this.members = options.members.map((m) => ({
      ...m,
      status: "idle",
      roundsSpoken: 0,
    }));
    this.board = {
      goal: options.topic,
      findings: [],
      decisions: [],
      todos: [],
    };
    this.budget = {
      maxRounds: options.maxRounds ?? 6,
      maxUsd: options.maxUsd,
      maxTokens: options.maxTokens,
      spentUsd: 0,
      spentTokens: 0,
    };
  }

  on(listener: (event: MeetingEvent) => void): () => void {
    this.listeners.add(listener);
    return () => this.listeners.delete(listener);
  }

  private emit(event: MeetingEvent): void {
    for (const listener of this.listeners) listener(event);
  }

  snapshot(): MeetingSnapshot {
    return structuredClone({
      topic: this.options.topic,
      phase: this.phase,
      round: this.round,
      members: this.members,
      messages: this.messages,
      board: this.board,
      budget: this.budget,
    });
  }

  /** Process detail for one member; never part of synced context. */
  processLogOf(memberId: string): string | undefined {
    return this.processLogs.get(memberId);
  }

  /** Permission questions waiting on the host, oldest first. */
  pendingPermissionRequests(): MeetingPermissionRequest[] {
    return [...this.pendingPermissions.values()].map((entry) =>
      structuredClone(entry.request),
    );
  }

  /**
   * Answer a forwarded permission question. `optionId` must be one of the
   * request's options; null denies. Returns false for unknown requests or
   * options, so a stale surface cannot approve something it never saw.
   */
  resolvePermission(requestId: string, optionId: string | null): boolean {
    const pending = this.pendingPermissions.get(requestId);
    if (!pending) return false;
    if (
      optionId !== null &&
      !pending.request.options.some((option) => option.id === optionId)
    ) {
      return false;
    }
    this.pendingPermissions.delete(requestId);
    pending.resolve(optionId);
    this.emit({ type: "permissionResolved", requestId, optionId });
    return true;
  }

  private requestPermission(
    member: MeetingMember,
    signal: AbortSignal,
    ask: {
      title: string;
      detail?: string;
      options: MeetingPermissionRequest["options"];
    },
  ): Promise<string | null> {
    if (signal.aborted || this.stopped) return Promise.resolve(null);
    const request: MeetingPermissionRequest = {
      id: nextId("perm"),
      memberId: member.id,
      title: ask.title,
      detail: ask.detail,
      options: ask.options,
    };
    return new Promise((resolve) => {
      const onAbort = () => {
        if (this.pendingPermissions.delete(request.id)) {
          this.emit({
            type: "permissionResolved",
            requestId: request.id,
            optionId: null,
          });
          resolve(null);
        }
      };
      signal.addEventListener("abort", onAbort, { once: true });
      this.pendingPermissions.set(request.id, {
        request,
        resolve: (optionId) => {
          signal.removeEventListener("abort", onAbort);
          resolve(optionId);
        },
      });
      this.emit({ type: "permission", request: structuredClone(request) });
    });
  }

  /**
   * Context ledger: bytes of synced context each member would receive for
   * a fresh instruction. Process logs are excluded by construction; this
   * is the number that must grow additively, not multiplicatively.
   */
  contextLedger(
    instruction = "",
  ): Array<{ memberId: string; syncedBytes: number }> {
    const encoder = new TextEncoder();
    return this.members.map((member) => ({
      memberId: member.id,
      syncedBytes: encoder.encode(this.contextFor(member, instruction)).length,
    }));
  }

  private setPhase(phase: MeetingPhase): void {
    this.phase = phase;
    this.emit({ type: "phase", phase, round: this.round });
  }

  private post(
    authorId: string,
    body: string,
    phase = this.phase,
  ): MeetingMessage {
    const message: MeetingMessage = {
      id: nextId("msg"),
      round: this.round,
      phase,
      authorId,
      body: capBody(body.trim()),
      mentions: parseMentions(body, this.members),
      ts: this.now(),
    };
    this.messages.push(message);
    this.absorbBoardMarkers(message);
    this.emit({ type: "message", message: structuredClone(message) });
    return message;
  }

  /**
   * Members (and the host) pin board items with line markers:
   * `FINDING: ...`, `DECISION: ...`, `TODO: ...`.
   */
  private absorbBoardMarkers(message: MeetingMessage): void {
    let changed = false;
    for (const line of message.body.split("\n")) {
      const match = line.match(/^\s*(FINDING|DECISION|TODO):\s*(.+)$/i);
      if (!match) continue;
      const bucket =
        match[1].toUpperCase() === "FINDING"
          ? this.board.findings
          : match[1].toUpperCase() === "DECISION"
            ? this.board.decisions
            : this.board.todos;
      const item = match[2].trim();
      if (item && !bucket.includes(item)) {
        bucket.push(item);
        changed = true;
      }
    }
    if (changed)
      this.emit({ type: "board", board: structuredClone(this.board) });
  }

  private budgetExhausted(): string | undefined {
    if (this.round >= this.budget.maxRounds) {
      return `round limit reached (${this.budget.maxRounds})`;
    }
    if (
      this.budget.maxUsd !== undefined &&
      this.budget.spentUsd >= this.budget.maxUsd
    ) {
      return `budget reached ($${this.budget.spentUsd.toFixed(2)} of $${this.budget.maxUsd})`;
    }
    if (
      this.budget.maxTokens !== undefined &&
      this.budget.spentTokens >= this.budget.maxTokens
    ) {
      return `token budget reached (${this.budget.spentTokens} of ${this.budget.maxTokens})`;
    }
    return undefined;
  }

  /**
   * The exact context a member receives: board plus synced bodies.
   * Process logs are structurally absent here, which is the point.
   */
  contextFor(member: MeetingMember, instruction: string): string {
    const board = [
      `Goal: ${this.board.goal}`,
      ...this.board.findings.map((f) => `Finding: ${f}`),
      ...this.board.decisions.map((d) => `Decision: ${d}`),
      ...this.board.todos.map((t) => `Todo: ${t}`),
    ].join("\n");
    const entries = this.messages.map((m) => {
      const author =
        m.authorId === "host"
          ? "Host"
          : (this.members.find((x) => x.id === m.authorId)?.name ?? m.authorId);
      const body =
        m.body.length > MEETING_CONTEXT_MESSAGE_CHARS
          ? `${m.body.slice(0, MEETING_CONTEXT_MESSAGE_CHARS)}…`
          : m.body;
      return `[round ${m.round} ${m.phase}] ${author}: ${body}`;
    });
    // The newest messages matter most and every member receives this context
    // each round, so older ones drop out once the transcript budget is spent.
    const kept: string[] = [];
    let used = 0;
    for (let index = entries.length - 1; index >= 0; index -= 1) {
      const entry = entries[index];
      if (used + entry.length > MEETING_CONTEXT_CHARS) break;
      kept.unshift(entry);
      used += entry.length + 2;
    }
    const omitted = entries.length - kept.length;
    const transcript = [
      ...(omitted > 0
        ? [`[${omitted} earlier message${omitted === 1 ? "" : "s"} omitted]`]
        : []),
      ...kept,
    ].join("\n\n");
    return [
      `You are ${member.name} (${member.role}) in a meeting room. Other members see only the conclusion body you return, never your tool calls or command output. Keep the body to conclusions, evidence summaries and open questions. Pin board items with lines starting FINDING:, DECISION: or TODO:.` +
        (member.worktreePath
          ? ` Your writable checkout is ${member.worktreePath} (branch ${member.branch ?? "unknown"}); write only inside it. Merging back needs the host's confirmation, so report what you changed in your body.`
          : ""),
      `## Board\n${board}`,
      transcript ? `## Meeting so far\n${transcript}` : "",
      `## Your task this round\n${instruction}`,
    ]
      .filter(Boolean)
      .join("\n\n");
  }

  private async dispatch(
    targets: MeetingMember[],
    instruction: string,
    phase: MeetingPhase,
  ): Promise<void> {
    this.setPhase(phase);
    await Promise.all(
      targets.map(async (member) => {
        if (this.stopped) return;
        const controller = new AbortController();
        this.controllers.set(member.id, controller);
        member.status = "working";
        member.failure = undefined;
        this.emit({ type: "member", member: structuredClone(member) });
        try {
          const result = await this.runner(
            structuredClone(member),
            this.contextFor(member, instruction),
            controller.signal,
            {
              requestPermission: (ask) =>
                this.requestPermission(member, controller.signal, ask),
            },
          );
          if (result.sessionId) member.sessionId = result.sessionId;
          if (result.processLog) {
            const prior = this.processLogs.get(member.id) ?? "";
            this.processLogs.set(member.id, prior + result.processLog);
          }
          if (result.usage?.tokens)
            this.budget.spentTokens += result.usage.tokens;
          if (result.usage?.usd) this.budget.spentUsd += result.usage.usd;
          this.emit({ type: "budget", budget: structuredClone(this.budget) });
          if (controller.signal.aborted || this.stopped) {
            member.status = "stopped";
          } else {
            member.status = "reported";
            member.roundsSpoken += 1;
            this.post(member.id, result.body, phase);
          }
        } catch (error) {
          member.status =
            controller.signal.aborted || this.stopped ? "stopped" : "failed";
          if (member.status === "failed") {
            member.failure =
              error instanceof Error ? error.message : String(error);
            this.post(
              "system",
              `${member.name} failed: ${member.failure}`,
              phase,
            );
          }
        } finally {
          this.controllers.delete(member.id);
          this.emit({ type: "member", member: structuredClone(member) });
        }
      }),
    );
    if (!this.stopped) this.setPhase("idle");
  }

  private beginRound(): boolean {
    const exhausted = this.budgetExhausted();
    if (exhausted) {
      this.post("system", `Meeting paused: ${exhausted}.`, "idle");
      return false;
    }
    if (this.stopped) return false;
    this.round += 1;
    return true;
  }

  /** Open the meeting: broadcast the topic, members work and report. */
  async start(): Promise<void> {
    if (!this.beginRound()) return;
    this.post("host", this.options.topic, "broadcast");
    await this.dispatch(
      this.members,
      "Work on the goal from your role's perspective, then report your conclusion body.",
      "report",
    );
  }

  /**
   * Host interjection. @mentions target those members only; without a
   * mention everyone gets a round. Returns after reports land.
   */
  async hostSay(text: string): Promise<void> {
    if (this.stopped) throw new Error("Meeting is stopped");
    const mentions = parseMentions(text, this.members);
    if (!this.beginRound()) {
      this.post("host", text, "broadcast");
      return;
    }
    this.post("host", text, "broadcast");
    const targets = mentions.length
      ? this.members.filter((m) => mentions.includes(m.id))
      : this.members;
    await this.dispatch(targets, text, "report");
  }

  /** Cross-review: each member reviews the others' latest reports. */
  async review(): Promise<void> {
    if (!this.beginRound()) return;
    await this.dispatch(
      this.members,
      "Review the other members' reports above. Challenge weak evidence, name disagreements explicitly, and confirm what holds. Report only your review conclusions.",
      "review",
    );
  }

  /** Summary by one member (default: first), then the meeting is done. */
  async summarize(memberId?: string): Promise<void> {
    if (!this.beginRound()) return;
    const summarizer =
      this.members.find((m) => m.id === memberId) ?? this.members[0];
    await this.dispatch(
      [summarizer],
      "Summarize the meeting: what was decided, what remains open, and the next actions with owners. Pin final items with DECISION: and TODO: lines.",
      "summary",
    );
    if (!this.stopped) this.setPhase("done");
  }

  /** Stop one member's current run; the meeting continues. */
  stopMember(memberId: string): void {
    this.controllers.get(memberId)?.abort();
  }

  /** Stop the whole meeting: every in-flight member is aborted. */
  stop(): void {
    this.stopped = true;
    for (const requestId of [...this.pendingPermissions.keys()]) {
      this.resolvePermission(requestId, null);
    }
    for (const controller of this.controllers.values()) controller.abort();
    for (const member of this.members) {
      if (member.status === "working") member.status = "stopped";
    }
    this.setPhase("stopped");
  }
}
