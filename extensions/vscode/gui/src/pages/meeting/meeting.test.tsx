import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import type { MeetingSnapshot, MemberRunner } from "core/meeting/types";
import { MemoryRouter } from "react-router-dom";
import { setLanguage } from "../../i18n";
import MeetingPage from "./index";
import {
  applyMeetingEvent,
  foldMeetingEvents,
  insertMention,
  mentionCandidates,
} from "./meetingState";
import { createMockMemberRunner, MOCK_MEETING_MEMBERS } from "./mockRunner";

beforeAll(() => setLanguage("zh"));

const baseSnapshot: MeetingSnapshot = {
  topic: "议题",
  phase: "idle",
  round: 0,
  members: [
    {
      id: "a",
      name: "架构",
      role: "architect",
      status: "idle",
      roundsSpoken: 0,
    },
    {
      id: "b",
      name: "评审",
      role: "reviewer",
      status: "idle",
      roundsSpoken: 0,
    },
  ],
  messages: [],
  board: { goal: "议题", findings: [], decisions: [], todos: [] },
  budget: { maxRounds: 6, spentUsd: 0, spentTokens: 0 },
};

describe("applyMeetingEvent", () => {
  it("folds message/member/board/phase/budget events", () => {
    const next = foldMeetingEvents(baseSnapshot, [
      { type: "phase", phase: "report", round: 1 },
      {
        type: "member",
        member: { ...baseSnapshot.members[0], status: "working" },
      },
      {
        type: "message",
        message: {
          id: "m1",
          round: 1,
          phase: "report",
          authorId: "a",
          body: "结论",
          mentions: [],
          ts: 1,
        },
      },
      {
        type: "board",
        board: { goal: "议题", findings: ["f1"], decisions: [], todos: [] },
      },
      {
        type: "budget",
        budget: { maxRounds: 6, spentUsd: 0.01, spentTokens: 100 },
      },
    ]);
    expect(next.phase).toBe("report");
    expect(next.round).toBe(1);
    expect(next.members[0].status).toBe("working");
    expect(next.members[1].status).toBe("idle");
    expect(next.messages).toHaveLength(1);
    expect(next.board.findings).toEqual(["f1"]);
    expect(next.budget.spentTokens).toBe(100);
    // Original snapshot untouched.
    expect(baseSnapshot.messages).toHaveLength(0);
  });

  it("dedupes a repeated message event", () => {
    const message = {
      id: "m1",
      round: 1,
      phase: "report" as const,
      authorId: "a",
      body: "结论",
      mentions: [],
      ts: 1,
    };
    const once = applyMeetingEvent(baseSnapshot, { type: "message", message });
    const twice = applyMeetingEvent(once, { type: "message", message });
    expect(twice.messages).toHaveLength(1);
  });
});

describe("mention helpers", () => {
  const members = baseSnapshot.members;
  it("matches a trailing @partial, including Chinese names", () => {
    expect(mentionCandidates("@架", members)?.map((m) => m.id)).toEqual(["a"]);
    expect(mentionCandidates("请 @", members)).toHaveLength(2);
    expect(mentionCandidates("请 @架构 看", members)).toBeNull();
    expect(mentionCandidates("没有提及", members)).toBeNull();
  });

  it("inserts the picked mention and moves the caret after it", () => {
    const next = insertMention("请 @架 后面", 4, "架构");
    expect(next.text).toBe("请 @架构  后面");
    expect(next.caret).toBe(6);
  });
});

describe("mock runner", () => {
  it("returns a labelled simulated body with board markers and process", async () => {
    const runner = createMockMemberRunner({ delayMs: 0 });
    const member = {
      ...MOCK_MEETING_MEMBERS[0],
      status: "working" as const,
      roundsSpoken: 0,
    };
    const result = await runner(member, "task", new AbortController().signal);
    expect(result.body).toContain("FINDING:");
    expect(result.processLog).toContain("[mock]");
    expect(result.usage?.tokens).toBeGreaterThan(0);
  });

  it("rejects promptly on abort", async () => {
    const runner = createMockMemberRunner({ delayMs: 10_000 });
    const controller = new AbortController();
    const member = {
      ...MOCK_MEETING_MEMBERS[0],
      status: "working" as const,
      roundsSpoken: 0,
    };
    const pending = runner(member, "task", controller.signal);
    controller.abort();
    await expect(pending).rejects.toThrow("aborted");
  });
});

function renderPage(runner: MemberRunner) {
  return render(
    <MemoryRouter>
      <MeetingPage runner={runner} topic="测试议题" />
    </MemoryRouter>,
  );
}

describe("MeetingPage", () => {
  it("runs a round through the room: reports, board and budget render from events", async () => {
    const prompts: string[] = [];
    const runner: MemberRunner = async (member, prompt) => {
      prompts.push(`${member.id}:${prompt.includes("Your task")}`);
      return {
        body: `${member.name}汇报正文\nFINDING: ${member.name}的发现`,
        sessionId: `s-${member.id}`,
        usage: { tokens: 100, usd: 0.001 },
        processLog: `[tool] ${member.name} ran something\n`,
      };
    };
    renderPage(runner);

    expect(await screen.findByText("架构汇报正文")).toBeInTheDocument();
    expect(await screen.findByText("评审汇报正文")).toBeInTheDocument();
    // Board absorbed the FINDING markers via the room, not the UI.
    // Once in the bubble, once pinned on the board.
    expect(screen.getAllByText("架构的发现").length).toBeGreaterThanOrEqual(2);
    expect(screen.getAllByText(/第 1\/6 轮/).length).toBeGreaterThanOrEqual(1);
    expect(screen.getByText(/300 tokens/)).toBeInTheDocument();
    // Real runner injected: no mock badge.
    expect(screen.queryByText("模拟成员")).not.toBeInTheDocument();
    expect(prompts).toHaveLength(3);

    // Avatar opens the process drawer with the member's own log.
    fireEvent.click(screen.getAllByTitle("查看架构的过程")[0]);
    expect(
      await screen.findByText(/\[tool\] 架构 ran something/),
    ).toBeInTheDocument();
    expect(screen.getByText(/s-arch/)).toBeInTheDocument();
  });

  it("@mention in the host input targets only that member", async () => {
    const calls: string[] = [];
    const runner: MemberRunner = async (member) => {
      calls.push(member.id);
      return { body: `${member.name}正文` };
    };
    renderPage(runner);
    await screen.findByText("架构正文");
    calls.length = 0;

    const input = screen.getByLabelText(/主持发言/);
    fireEvent.change(input, { target: { value: "@评审 请复核" } });
    fireEvent.click(screen.getByRole("button", { name: /发送/ }));

    await waitFor(() => expect(calls).toEqual(["review"]));
    expect(await screen.findByText(/请复核/)).toBeInTheDocument();
  });

  it("mention picker inserts the member name", async () => {
    const runner: MemberRunner = async (member) => ({
      body: `${member.name}正文`,
    });
    renderPage(runner);
    await screen.findByText("架构正文");

    const input = screen.getByLabelText(/主持发言/) as HTMLTextAreaElement;
    fireEvent.change(input, { target: { value: "@评" } });
    const option = await screen.findByRole("option", { name: /评审/ });
    fireEvent.mouseDown(option);
    expect(input.value).toBe("@评审 ");
  });

  it("stop-all aborts the meeting and offers a new one", async () => {
    const runner: MemberRunner = (_member, _prompt, signal) =>
      new Promise((_resolve, reject) => {
        signal.addEventListener("abort", () => reject(new Error("aborted")));
      });
    renderPage(runner);
    expect(await screen.findByText(/工作中…/)).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: /喊停/ }));
    expect(await screen.findByText("已喊停")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "新组会" })).toBeInTheDocument();
  });

  it("stopping one member leaves the others working", async () => {
    const runner: MemberRunner = (_member, _prompt, signal) =>
      new Promise((_resolve, reject) => {
        signal.addEventListener("abort", () => reject(new Error("aborted")));
      });
    renderPage(runner);
    await screen.findByText(/工作中…/);

    fireEvent.click(screen.getByRole("button", { name: "停止架构" }));
    await waitFor(() =>
      expect(
        screen.queryByRole("button", { name: "停止架构" }),
      ).not.toBeInTheDocument(),
    );
    expect(
      screen.getByRole("button", { name: "停止实现" }),
    ).toBeInTheDocument();
    expect(screen.queryByText("已喊停")).not.toBeInTheDocument();
  });
});
