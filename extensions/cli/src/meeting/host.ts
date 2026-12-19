import {
  MeetingRoom,
  type MeetingMember,
  type MeetingMessage,
  type MeetingSnapshot,
  type MemberRunner,
} from "core/meeting/index.js";
import {
  AcpMemberSession,
  WorktreeManager,
  resolveKernel,
  type KernelConfig,
} from "core/meeting/node/index.js";

import { t } from "../i18n/index.js";

import { loadMeetingKernels } from "./kernels.js";
import {
  builtInRoleNames,
  createDefaultMemberRunner,
  roleIsDispatchable,
} from "./memberRunner.js";
import type { MeetingCommand } from "./parse.js";

/**
 * The CLI's one meeting room.
 *
 * A round runs in the background by default: a slash command result is a
 * one-shot string, so awaiting the round inside the handler would block
 * the composer for the whole round and `/meeting stop` could never be
 * typed. Instead the handler returns at once, reports accumulate in the
 * room, and `/meeting status` prints the bodies that have not been shown
 * yet. `--wait` opts back into awaiting, for headless use and for anyone
 * who wants the reports inline.
 *
 * The known gap that follows: nothing pushes a report to the terminal the
 * moment it lands. The CLI has no async command-output channel today (the
 * message queue enqueues prompts for the main agent, which a report is
 * not), so status is pull-based until a panel surface exists.
 */

export interface MeetingHostDeps {
  createRunner: () => MemberRunner;
  /** Reject unknown roles before a room exists. */
  roleIsDispatchable: (role: string) => boolean;
  availableRoles: () => string[];
  /** External kernels available as `acp:<id>` members. */
  loadKernels?: () => { kernels: KernelConfig[]; errors: string[] };
  /** Workspace the meeting runs in. Defaults to the process cwd. */
  cwd?: () => string;
  /** Test seam for external member sessions. */
  createAcpSession?: (kernel: KernelConfig, cwd: string) => AcpMemberSession;
  /** Test seam for worktree isolation. */
  createWorktreeManager?: (repoRoot: string, roomId: string) => WorktreeManager;
}

type StartCommand = Extract<MeetingCommand, { kind: "start" }>;

let roomSequence = 0;

export class MeetingHost {
  private room: MeetingRoom | undefined;
  private worktrees: WorktreeManager | undefined;
  private readonly acpSessions = new Map<string, AcpMemberSession>();
  /** The in-flight round, if any. Never rejects: errors land in the room. */
  private running: Promise<void> | undefined;
  /** Messages already printed to the terminal. */
  private printedCount = 0;

  constructor(private readonly deps: MeetingHostDeps) {}

  /** Test/inspection seam: the live room, if one was ever opened. */
  get currentRoom(): MeetingRoom | undefined {
    return this.room;
  }

  get isRunning(): boolean {
    return this.running !== undefined;
  }

  async handle(command: MeetingCommand): Promise<string> {
    switch (command.kind) {
      case "error":
        return `${t("meeting.invalidArgs", { detail: command.detail })}\n${t("meeting.usage")}`;
      case "start":
        return this.start(command);
      case "status":
        return this.status();
      case "stop":
        return this.stop(command.member);
      case "say":
        return this.runRound(command.wait, (room) =>
          room.hostSay(command.text),
        );
      case "review":
        return this.runRound(command.wait, (room) => room.review());
      case "summary":
        return this.runRound(command.wait, (room) => room.summarize());
      case "merge":
        return this.merge(command.member, command.confirm);
      case "permissions":
        return this.permissions();
      case "approve":
        return this.answerPermission(command.requestId, command.optionId);
      case "deny":
        return this.answerPermission(command.requestId, null);
    }
  }

  private async start(command: StartCommand): Promise<string> {
    if (this.running) return t("meeting.alreadyRunning");

    // Member specs: native role names, or `acp:<kernelId>` for an
    // external kernel. Both are validated before a room exists, so a
    // typo fails here instead of as a member failure mid-round.
    const { kernels, errors: kernelErrors } = (
      this.deps.loadKernels ?? (() => loadMeetingKernels(this.cwd()))
    )();
    const unknownRoles: string[] = [];
    const specs: Array<{
      kind: "native" | "acp";
      role: string;
      kernel?: KernelConfig;
    }> = [];
    for (const spec of command.members) {
      if (spec.startsWith("acp:")) {
        try {
          const kernel = resolveKernel(kernels, spec.slice(4));
          specs.push({ kind: "acp", role: "external", kernel });
        } catch (error) {
          return [
            error instanceof Error ? error.message : String(error),
            ...kernelErrors,
          ].join("\n");
        }
      } else if (!this.deps.roleIsDispatchable(spec)) {
        unknownRoles.push(spec);
      } else {
        specs.push({ kind: "native", role: spec });
      }
    }
    if (unknownRoles.length > 0) {
      return t("meeting.unknownRole", {
        roles: unknownRoles.join(", "),
        available: this.deps.availableRoles().join(", "),
      });
    }

    // Duplicate roles/kernels are allowed; names stay unique so mentions
    // can tell members apart. External members are named by kernel id.
    const seen = new Map<string, number>();
    const members = specs.map((spec) => {
      const base = spec.kind === "acp" ? spec.kernel!.id : spec.role;
      const count = (seen.get(base) ?? 0) + 1;
      seen.set(base, count);
      const name = count === 1 ? base : `${base}-${count}`;
      return {
        id: name,
        name,
        role: spec.role,
        kind: spec.kind,
        kernelId: spec.kernel?.id,
        kernelName: spec.kernel?.name,
        worktreePath: undefined as string | undefined,
        branch: undefined as string | undefined,
      };
    });

    this.disposeSessions();
    this.worktrees = undefined;
    const notes: string[] = [...kernelErrors];
    if (command.isolate) {
      const manager = (
        this.deps.createWorktreeManager ??
        ((repoRoot, roomId) => new WorktreeManager(repoRoot, roomId))
      )(this.cwd(), `room-${Date.now()}-${++roomSequence}`);
      if (await manager.isUsable()) {
        this.worktrees = manager;
        for (const member of members) {
          const worktree = await manager.createFor(member.id);
          member.worktreePath = worktree.path;
          member.branch = worktree.branch;
        }
        notes.push(t("meeting.isolatedNote"));
      } else {
        notes.push(t("meeting.notGitNote"));
      }
    } else {
      notes.push(t("meeting.sharedNote"));
    }

    const nativeRunner = this.deps.createRunner();
    const runner: MemberRunner = (member, prompt, signal, context) => {
      if (member.kind === "acp") {
        return this.acpSessionFor(member, specs, members).run(
          member,
          prompt,
          signal,
          context,
        );
      }
      return nativeRunner(member, prompt, signal, context);
    };

    this.room = new MeetingRoom({
      topic: command.topic,
      members,
      runner,
      maxRounds: command.maxRounds,
      maxUsd: command.maxUsd,
      maxTokens: command.maxTokens,
    });
    this.printedCount = 0;

    const header = [
      t("meeting.started", {
        topic: command.topic,
        members: members
          .map(
            (member) =>
              member.name +
              (member.kind === "acp" ? ` (${member.kernelName})` : ""),
          )
          .join(", "),
        rounds: command.maxRounds,
      }),
      ...notes,
    ].join("\n");
    const round = this.launch(() => this.room!.start());
    if (!command.wait) {
      return `${header}\n${t("meeting.hint")}`;
    }
    await round;
    return [header, this.drainReports(), this.footer()]
      .filter(Boolean)
      .join("\n\n");
  }

  private cwd(): string {
    return this.deps.cwd?.() ?? process.cwd();
  }

  private acpSessionFor(
    member: MeetingMember,
    specs: Array<{ kind: string; kernel?: KernelConfig }>,
    members: Array<{ id: string }>,
  ): AcpMemberSession {
    let session = this.acpSessions.get(member.id);
    if (!session) {
      const index = members.findIndex(
        (candidate) => candidate.id === member.id,
      );
      const kernel = specs[index]?.kernel;
      if (!kernel) {
        throw new Error(`Member ${member.name} has no external kernel.`);
      }
      const cwd = member.worktreePath ?? this.cwd();
      session = (
        this.deps.createAcpSession ??
        ((k, dir) => new AcpMemberSession({ kernel: k, cwd: dir }))
      )(kernel, cwd);
      this.acpSessions.set(member.id, session);
    }
    return session;
  }

  private disposeSessions(): void {
    for (const session of this.acpSessions.values()) session.dispose();
    this.acpSessions.clear();
  }

  private permissions(): string {
    if (!this.room) return t("meeting.noMeeting");
    const pending = this.room.pendingPermissionRequests();
    if (pending.length === 0) return t("meeting.noPermissions");
    const snapshot = this.room.snapshot();
    return pending
      .map((request) => {
        const member = snapshot.members.find((m) => m.id === request.memberId);
        return [
          `${request.id} - ${member?.name ?? request.memberId}: ${request.title}`,
          request.detail ? `  ${request.detail}` : "",
          `  options: ${request.options.map((o) => o.id).join(", ")}`,
          `  /meeting approve ${request.id} [option] | /meeting deny ${request.id}`,
        ]
          .filter(Boolean)
          .join("\n");
      })
      .join("\n\n");
  }

  private answerPermission(
    requestId: string,
    optionId: string | null | undefined,
  ): string {
    if (!this.room) return t("meeting.noMeeting");
    const pending = this.room
      .pendingPermissionRequests()
      .find((request) => request.id === requestId);
    if (!pending) return t("meeting.unknownPermission", { id: requestId });
    const chosen =
      optionId === null
        ? null
        : (optionId ??
          pending.options.find((option) => option.kind?.startsWith("allow"))
            ?.id ??
          pending.options[0]?.id ??
          null);
    if (!this.room.resolvePermission(requestId, chosen)) {
      return t("meeting.unknownPermissionOption", {
        id: requestId,
        option: String(chosen),
        options: pending.options.map((option) => option.id).join(", "),
      });
    }
    return chosen
      ? t("meeting.permissionApproved", { id: requestId, option: chosen })
      : t("meeting.permissionDenied", { id: requestId });
  }

  private async merge(memberName: string, confirm: boolean): Promise<string> {
    if (!this.room) return t("meeting.noMeeting");
    if (this.running) return t("meeting.busy");
    const member = this.room
      .snapshot()
      .members.find(
        (candidate) =>
          candidate.name.toLowerCase() === memberName.toLowerCase(),
      );
    if (!member) return t("meeting.unknownMember", { name: memberName });
    if (!this.worktrees?.get(member.id)) {
      return t("meeting.noWorktree", { name: member.name });
    }
    try {
      if (!confirm) {
        const plan = await this.worktrees.planMerge(member.id);
        if (plan.empty) return t("meeting.mergeEmpty", { name: member.name });
        return [
          t("meeting.mergePlan", {
            name: member.name,
            branch: plan.branch,
            files: plan.changedFiles.join(", "),
          }),
          plan.diffStat,
          plan.conflicts.length > 0
            ? t("meeting.mergeConflicts", {
                files: plan.conflicts.join(", "),
              })
            : t("meeting.mergeClean", { name: member.name }),
        ]
          .filter(Boolean)
          .join("\n");
      }
      const plan = await this.worktrees.applyMerge(member.id, {
        confirmed: true,
      });
      return t("meeting.merged", {
        name: member.name,
        files: plan.changedFiles.join(", "),
      });
    } catch (error) {
      return error instanceof Error ? error.message : String(error);
    }
  }

  private async runRound(
    wait: boolean,
    launch: (room: MeetingRoom) => Promise<void>,
  ): Promise<string> {
    if (!this.room) return t("meeting.noMeeting");
    if (this.running) return t("meeting.busy");
    if (this.room.snapshot().phase === "stopped") {
      return t("meeting.noMeeting");
    }
    const round = this.launch(() => launch(this.room!));
    if (!wait) return `${t("meeting.roundStarted")}\n${t("meeting.hint")}`;
    await round;
    return [this.drainReports(), this.footer()].filter(Boolean).join("\n\n");
  }

  /** Track a round without letting its failure escape into the handler. */
  private launch(run: () => Promise<void>): Promise<void> {
    const tracked = run()
      .catch(() => {
        // Member failures are posted to the room by the room itself; a
        // rejection here is a host-level fault with nowhere better to go
        // than the status view, which shows the phase it died in.
      })
      .finally(() => {
        if (this.running === tracked) this.running = undefined;
      });
    this.running = tracked;
    return tracked;
  }

  private status(): string {
    if (!this.room) return `${t("meeting.noMeeting")}\n${t("meeting.usage")}`;
    const snapshot = this.room.snapshot();
    const lines = [
      t("meeting.statusHeader", {
        topic: snapshot.topic,
        phase: snapshot.phase,
        round: snapshot.round,
        maxRounds: snapshot.budget.maxRounds,
      }),
      ...snapshot.members.map(
        (member) =>
          `  ${member.name} (${member.kind === "acp" ? member.kernelName : member.role}) - ${member.status}` +
          (member.branch ? ` - ${member.branch}` : "") +
          (member.sessionId ? ` - ${member.sessionId}` : "") +
          (member.failure ? `\n    failed: ${member.failure}` : ""),
      ),
      t("meeting.budgetLine", {
        tokens: snapshot.budget.spentTokens,
        usd: snapshot.budget.spentUsd.toFixed(4),
      }),
    ];
    const board = [
      ...snapshot.board.findings.map((item) => `  FINDING: ${item}`),
      ...snapshot.board.decisions.map((item) => `  DECISION: ${item}`),
      ...snapshot.board.todos.map((item) => `  TODO: ${item}`),
    ];
    if (board.length > 0) lines.push(t("meeting.boardHeader"), ...board);

    const pending = this.room.pendingPermissionRequests();
    if (pending.length > 0) {
      lines.push(
        "",
        t("meeting.permissionsWaiting", { count: pending.length }),
        this.permissions(),
      );
    }
    const reports = this.drainReports();
    lines.push("", reports || t("meeting.noNewReports"));
    if (this.running) lines.push(t("meeting.hint"));
    return lines.join("\n");
  }

  private stop(memberName?: string): string {
    if (!this.room) return t("meeting.noMeeting");
    if (memberName) {
      const member = this.room
        .snapshot()
        .members.find(
          (candidate) =>
            candidate.name.toLowerCase() === memberName.toLowerCase(),
        );
      if (!member) return t("meeting.unknownMember", { name: memberName });
      this.room.stopMember(member.id);
      return t("meeting.memberStopped", { name: member.name });
    }
    this.room.stop();
    this.disposeSessions();
    const reports = this.drainReports();
    return [t("meeting.stopped"), reports].filter(Boolean).join("\n\n");
  }

  /**
   * Report bodies not yet printed. Host broadcasts are skipped - the user
   * typed them - but system lines (failures, budget pauses) print, since
   * they are the room talking back.
   */
  private drainReports(): string {
    if (!this.room) return "";
    const snapshot = this.room.snapshot();
    const fresh = snapshot.messages.slice(this.printedCount);
    this.printedCount = snapshot.messages.length;
    return fresh
      .filter((message) => message.authorId !== "host")
      .map((message) => formatMessage(message, snapshot))
      .join("\n\n");
  }

  private footer(): string {
    if (!this.room) return "";
    const snapshot = this.room.snapshot();
    return t("meeting.budgetLine", {
      tokens: snapshot.budget.spentTokens,
      usd: snapshot.budget.spentUsd.toFixed(4),
    });
  }
}

function formatMessage(
  message: MeetingMessage,
  snapshot: MeetingSnapshot,
): string {
  const author =
    message.authorId === "system"
      ? "system"
      : (snapshot.members.find((member) => member.id === message.authorId)
          ?.name ?? message.authorId);
  return `[round ${message.round} - ${author}]\n${message.body}`;
}

/** The process-wide room the slash command drives. */
export const meetingHost = new MeetingHost({
  createRunner: createDefaultMemberRunner,
  roleIsDispatchable,
  availableRoles: builtInRoleNames,
});
