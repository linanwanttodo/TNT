/**
 * Extension-host meeting service: owns the one meeting room, its member
 * sessions (native engine turns and external kernels), worktree
 * isolation, permission forwarding and merge confirmation.
 *
 * Deliberately free of `vscode` imports so it can be unit tested; the
 * messenger injects workspace/config/model access and the event sink.
 * The panel never runs members itself: it renders the snapshot and
 * applies pushed `meeting/event`s.
 */

import type {
  MeetingCreateRequest,
  MeetingEvent,
  MeetingHostState,
  MeetingMember,
  MeetingMergePlanView,
  MemberRunner,
} from "core/meeting/types";
import {
  mergeDiscoveredKernels,
  type ExternalDiscoveryResult,
} from "core/acp/externalDiscovery";
import { MeetingRoom } from "core/meeting/room";
import {
  AcpMemberSession,
  WorktreeManager,
  listKernels,
  parseKernelRegistry,
  resolveKernel,
  type KernelConfig,
} from "core/meeting/node/index";

export interface MeetingHostDeps {
  workspaceRoot: () => string | undefined;
  /** Raw `tnt.acp.kernels` setting value. */
  kernelSetting: () => unknown;
  /** Whether to scan other tools' ACP configs. Defaults to off unless wired. */
  getDiscoverExternal?: () => boolean;
  discoverExternal?: () => ExternalDiscoveryResult;
  /**
   * Native member execution. Receives the member (with worktree), the
   * room prompt, abort signal and permission forwarder.
   */
  nativeRunner: MemberRunner;
  emit: (event: MeetingEvent) => void;
  createAcpSession?: (kernel: KernelConfig, cwd: string) => AcpMemberSession;
  createWorktreeManager?: (repoRoot: string, roomId: string) => WorktreeManager;
}

let roomSequence = 0;

export class MeetingHostService {
  private room: MeetingRoom | undefined;
  private worktrees: WorktreeManager | undefined;
  private readonly acpSessions = new Map<string, AcpMemberSession>();
  private isolationNote: string | undefined;
  private running: Promise<void> | undefined;
  private unsubscribe: (() => void) | undefined;

  constructor(private readonly deps: MeetingHostDeps) {}

  private kernels(): { kernels: KernelConfig[]; errors: string[] } {
    const parsed = parseKernelRegistry(this.deps.kernelSetting());
    if (this.deps.getDiscoverExternal?.() === false) return parsed;
    const discovery = this.deps.discoverExternal?.();
    if (!discovery) return parsed;
    const merged = mergeDiscoveredKernels({
      configured: parsed.kernels,
      discovered: discovery.backends,
    });
    return {
      kernels: merged.kernels,
      errors: [...parsed.errors, ...discovery.warnings],
    };
  }

  state(): MeetingHostState {
    const { kernels, errors } = this.kernels();
    return {
      snapshot: this.room?.snapshot() ?? null,
      pendingPermissions: this.room?.pendingPermissionRequests() ?? [],
      kernels: listKernels(kernels),
      kernelErrors: errors,
      isolationNote: this.isolationNote,
      running: this.running !== undefined,
    };
  }

  async create(request: MeetingCreateRequest): Promise<MeetingHostState> {
    if (this.running) {
      throw new Error("A meeting round is still running; stop it first.");
    }
    if (!request.topic.trim()) throw new Error("A meeting needs a topic.");
    if (request.members.length === 0) {
      throw new Error("A meeting needs at least one member.");
    }
    if (request.members.length > 8) {
      throw new Error("A meeting allows at most 8 members.");
    }
    const { kernels } = this.kernels();
    const seen = new Map<string, number>();
    const members = request.members.map((spec) => {
      const kernel =
        spec.kind === "acp"
          ? resolveKernel(kernels, spec.kernelId ?? "")
          : undefined;
      const base =
        spec.name?.trim() || (spec.kind === "acp" ? kernel!.id : spec.role);
      const count = (seen.get(base) ?? 0) + 1;
      seen.set(base, count);
      const name = count === 1 ? base : `${base}-${count}`;
      return {
        id: name,
        name,
        role: spec.kind === "acp" ? "external" : spec.role,
        kind: spec.kind,
        kernelId: kernel?.id,
        kernelName: kernel?.name,
        kernel,
        worktreePath: undefined as string | undefined,
        branch: undefined as string | undefined,
      };
    });

    this.disposeSessions();
    this.worktrees = undefined;
    this.isolationNote = undefined;
    const workspace = this.deps.workspaceRoot();
    if (request.isolate !== false) {
      if (!workspace) {
        this.isolationNote =
          "No workspace folder is open, so members run without worktree isolation.";
      } else {
        const manager = (
          this.deps.createWorktreeManager ??
          ((root, roomId) => new WorktreeManager(root, roomId))
        )(workspace, `room-${Date.now()}-${++roomSequence}`);
        if (await manager.isUsable()) {
          this.worktrees = manager;
          for (const member of members) {
            const worktree = await manager.createFor(member.id);
            member.worktreePath = worktree.path;
            member.branch = worktree.branch;
          }
        } else {
          this.isolationNote =
            "Workspace is not a git checkout with commits, so members share it without worktree isolation.";
        }
      }
    } else {
      this.isolationNote =
        "Members share the workspace; worktree isolation is off for this meeting.";
    }

    const runner: MemberRunner = (member, prompt, signal, context) => {
      if (member.kind === "acp") {
        return this.acpSessionFor(member, members, workspace).run(
          member,
          prompt,
          signal,
          context,
        );
      }
      return this.deps.nativeRunner(member, prompt, signal, context);
    };

    this.unsubscribe?.();
    this.room = new MeetingRoom({
      topic: request.topic.trim(),
      members: members.map(({ kernel: _kernel, ...member }) => member),
      runner,
      maxRounds: request.maxRounds ?? 6,
      maxUsd: request.maxUsd,
      maxTokens: request.maxTokens,
    });
    this.unsubscribe = this.room.on((event) => this.deps.emit(event));
    this.launch(() => this.room!.start());
    return this.state();
  }

  say(text: string): MeetingHostState {
    const room = this.requireRoom();
    if (!text.trim()) throw new Error("Host message is empty.");
    this.launch(() => room.hostSay(text.trim()));
    return this.state();
  }

  review(): MeetingHostState {
    const room = this.requireRoom();
    this.launch(() => room.review());
    return this.state();
  }

  summarize(): MeetingHostState {
    const room = this.requireRoom();
    this.launch(() => room.summarize());
    return this.state();
  }

  stop(memberId?: string): MeetingHostState {
    const room = this.requireRoom();
    if (memberId) {
      room.stopMember(memberId);
    } else {
      room.stop();
      this.disposeSessions();
    }
    return this.state();
  }

  answerPermission(
    requestId: string,
    optionId: string | null,
  ): MeetingHostState {
    const room = this.requireRoom();
    if (!room.resolvePermission(requestId, optionId)) {
      throw new Error(
        `Permission request ${requestId} is no longer pending, or option ${String(optionId)} is not valid for it.`,
      );
    }
    return this.state();
  }

  async mergePlan(memberId: string): Promise<MeetingMergePlanView> {
    return this.requireWorktrees(memberId).planMerge(memberId);
  }

  async mergeApply(
    memberId: string,
    confirmed: boolean,
  ): Promise<MeetingMergePlanView> {
    if (this.running) {
      throw new Error("Wait for the current round to finish before merging.");
    }
    return this.requireWorktrees(memberId).applyMerge(memberId, { confirmed });
  }

  processLog(memberId: string): { processLog: string | null } {
    return { processLog: this.room?.processLogOf(memberId) ?? null };
  }

  /** Test seam. */
  get currentRoom(): MeetingRoom | undefined {
    return this.room;
  }

  get isRunning(): boolean {
    return this.running !== undefined;
  }

  private requireRoom(): MeetingRoom {
    if (!this.room) throw new Error("No meeting is open.");
    return this.room;
  }

  private requireWorktrees(memberId: string): WorktreeManager {
    this.requireRoom();
    if (!this.worktrees?.get(memberId)) {
      throw new Error(`Member ${memberId} has no isolated worktree to merge.`);
    }
    return this.worktrees;
  }

  private acpSessionFor(
    member: MeetingMember,
    members: Array<{ id: string; kernel?: KernelConfig }>,
    workspace: string | undefined,
  ): AcpMemberSession {
    let session = this.acpSessions.get(member.id);
    if (!session) {
      const kernel = members.find((m) => m.id === member.id)?.kernel;
      if (!kernel) throw new Error(`Member ${member.name} has no kernel.`);
      const cwd = member.worktreePath ?? workspace;
      if (!cwd) {
        throw new Error(
          `External member ${member.name} needs an open workspace folder to run in.`,
        );
      }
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

  private launch(run: () => Promise<void>): void {
    if (this.running) {
      throw new Error("A meeting round is still running.");
    }
    const tracked = run()
      .catch(() => {
        // Member failures are posted to the room; host-level rejections
        // (e.g. saying something after stop) have nowhere else to go.
      })
      .finally(() => {
        if (this.running === tracked) this.running = undefined;
      });
    this.running = tracked;
  }
}
