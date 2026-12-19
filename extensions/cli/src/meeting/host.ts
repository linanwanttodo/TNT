import {
  MeetingRoom,
  type MeetingMessage,
  type MeetingSnapshot,
  type MemberRunner,
} from "core/meeting/index.js";

import { t } from "../i18n/index.js";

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
}

type StartCommand = Extract<MeetingCommand, { kind: "start" }>;

export class MeetingHost {
  private room: MeetingRoom | undefined;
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
    }
  }

  private async start(command: StartCommand): Promise<string> {
    if (this.running) return t("meeting.alreadyRunning");
    const unknown = command.members.filter(
      (role) => !this.deps.roleIsDispatchable(role),
    );
    if (unknown.length > 0) {
      return t("meeting.unknownRole", {
        roles: unknown.join(", "),
        available: this.deps.availableRoles().join(", "),
      });
    }

    // Duplicate roles are allowed (two explorers, different briefs arrive
    // via @mention); names stay unique so mentions can tell them apart.
    const seen = new Map<string, number>();
    const members = command.members.map((role) => {
      const count = (seen.get(role) ?? 0) + 1;
      seen.set(role, count);
      const name = count === 1 ? role : `${role}-${count}`;
      return { id: name, name, role };
    });

    this.room = new MeetingRoom({
      topic: command.topic,
      members,
      runner: this.deps.createRunner(),
      maxRounds: command.maxRounds,
      maxUsd: command.maxUsd,
      maxTokens: command.maxTokens,
    });
    this.printedCount = 0;

    const header = t("meeting.started", {
      topic: command.topic,
      members: members.map((member) => member.name).join(", "),
      rounds: command.maxRounds,
    });
    const round = this.launch(() => this.room!.start());
    if (!command.wait) {
      return `${header}\n${t("meeting.hint")}`;
    }
    await round;
    return [header, this.drainReports(), this.footer()]
      .filter(Boolean)
      .join("\n\n");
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
          `  ${member.name} (${member.role}) - ${member.status}` +
          (member.sessionId ? ` - ${member.sessionId}` : ""),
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
