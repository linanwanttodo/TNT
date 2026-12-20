import type {
  MeetingMember,
  MemberRunner,
  MemberRunResult,
} from "core/meeting/types";

/**
 * MOCK member runner for the meeting panel MVP.
 *
 * This is NOT a real agent: it fabricates a short report per member so the
 * panel can be exercised end to end (room scheduling, event fold, board
 * markers, budget, stop chain) before the host protocol that runs real
 * member sessions lands. The panel labels itself as mock while this runner
 * is in use; swapping in the host runner is a one-line change at the call
 * site because both satisfy the core `MemberRunner` contract.
 */

export interface MockMemberSpec {
  id: string;
  name: string;
  role: string;
}

export const MOCK_MEETING_TOPIC =
  "评估把组会面板接到真实成员会话还缺什么（mock 演示议题）";

export const MOCK_MEETING_MEMBERS: MockMemberSpec[] = [
  { id: "arch", name: "架构", role: "architect" },
  { id: "impl", name: "实现", role: "implementer" },
  { id: "review", name: "评审", role: "reviewer" },
];

const REPORTS: Record<string, { body: string; process: string }> = {
  arch: {
    body: [
      "从架构看，房间只同步正文是对的：成员过程留在各自会话，上下文成本近似加法而不是乘法。",
      "FINDING: 正文同步 + 议题板标记已经能承载跨成员结论，过程日志不应进房间上下文",
      "TODO: 宿主协议需要把成员会话的最终正文回填 MemberRunResult.body",
    ].join("\n"),
    process: [
      "[mock] read core/meeting/types.ts",
      "[mock] read core/meeting/room.ts",
      "[mock] grep -rn MemberRunner core extensions",
    ].join("\n"),
  },
  impl: {
    body: [
      "实现侧缺的是宿主 runner：起子会话、把 prompt 喂进去、收正文与 usage、abort 时取消。",
      "FINDING: 面板已按 MeetingEvent 折叠渲染，换真实 runner 不需要改 UI",
      "TODO: 宿主实现 MemberRunner 并通过协议把事件推给面板",
    ].join("\n"),
    process: [
      "[mock] ls extensions/vscode/src",
      "[mock] grep -rn subagent extensions/vscode/src | head",
    ].join("\n"),
  },
  review: {
    body: [
      "评审角度先盯停止链和预算：喊停必须真的 abort 到每个成员，超轮次要明示而不是静默继续。",
      "DECISION: MVP 先只接原生子代理成员，外部内核成员放二期",
      "TODO: 真实联调时验证单成员停止不影响其他成员汇报",
    ].join("\n"),
    process: ["[mock] read docs: budget and stop chain"].join("\n"),
  },
};

function bodyFor(
  member: MeetingMember,
  prompt: string,
): { body: string; process: string } {
  const known = REPORTS[member.id];
  if (prompt.includes("Review the other members")) {
    return {
      body: [
        `（mock 评审）${member.name}看过其他成员的汇报：结论方向一致，证据还偏薄。`,
        "FINDING: 交叉评审能暴露证据缺口，但需要真实成员才有信息量",
      ].join("\n"),
      process: `[mock] ${member.name} cross-review pass`,
    };
  }
  if (prompt.includes("Summarize the meeting")) {
    return {
      body: [
        "（mock 汇总）本场结论：正文同步与议题板成立，缺宿主 runner 与协议推送。",
        "DECISION: 下一步先接宿主真实成员，再做外部内核成员",
        "TODO: 宿主 runner 联调后移除 mock 标注",
      ].join("\n"),
      process: `[mock] ${member.name} summary pass`,
    };
  }
  if (known) return known;
  return {
    body: `（mock）${member.name}（${member.role}）已收到议题，暂无真实结论——这是模拟汇报。`,
    process: `[mock] ${member.name} idle pass`,
  };
}

export interface MockRunnerOptions {
  /** Simulated work time per member run. Tests pass 0. */
  delayMs?: number;
}

export function createMockMemberRunner(
  options: MockRunnerOptions = {},
): MemberRunner {
  const delayMs = options.delayMs ?? 1400;
  const runs = new Map<string, number>();
  return (member, prompt, signal) =>
    new Promise<MemberRunResult>((resolve, reject) => {
      const run = (runs.get(member.id) ?? 0) + 1;
      runs.set(member.id, run);
      const { body, process } = bodyFor(member, prompt);
      const timer = setTimeout(() => {
        cleanup();
        resolve({
          body,
          sessionId: `mock-session-${member.id}`,
          usage: { tokens: 1200 + run * 137, usd: 0.004 + run * 0.001 },
          processLog: `${process}\n[mock] run #${run} finished\n`,
        });
      }, delayMs);
      const onAbort = () => {
        cleanup();
        reject(new Error("mock run aborted"));
      };
      const cleanup = () => {
        clearTimeout(timer);
        signal.removeEventListener("abort", onAbort);
      };
      if (signal.aborted) {
        onAbort();
        return;
      }
      signal.addEventListener("abort", onAbort);
    });
}
