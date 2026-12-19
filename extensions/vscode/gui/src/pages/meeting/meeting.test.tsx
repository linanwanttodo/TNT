import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { MeetingRoom } from "core/meeting/room";
import type {
  MeetingEvent,
  MeetingHostState,
  MeetingSnapshot,
  MemberRunner,
} from "core/meeting/types";
import { MemoryRouter } from "react-router-dom";
import { setLanguage } from "../../i18n";
import MeetingPage from "./index";
import {
  applyMeetingEvent,
  foldMeetingEvents,
  insertMention,
  mentionCandidates,
} from "./meetingState";
import type { MeetingClient } from "./meetingClient";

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

/**
 * Protocol-boundary test double: a real core MeetingRoom behind the
 * MeetingClient interface, the same shape the extension host serves.
 * Members run through the injected runner; events are pushed like the
 * host pushes them.
 */
function roomClient(runner: MemberRunner): {
  client: MeetingClient;
  created: () => unknown;
} {
  let room: MeetingRoom | null = null;
  let createdRequest: unknown;
  const listeners = new Set<(event: MeetingEvent) => void>();
  const state = (): MeetingHostState => ({
    snapshot: room?.snapshot() ?? null,
    pendingPermissions: room?.pendingPermissionRequests() ?? [],
    kernels: [
      {
        id: "ext-agent",
        name: "External Agent",
        command: "ext-agent",
        args: [],
        installed: true,
      },
    ],
    kernelErrors: [],
    running: false,
  });
  const launch = (run: () => Promise<void>) => {
    void run().catch(() => undefined);
    return state();
  };
  const client: MeetingClient = {
    getState: async () => state(),
    create: async (request) => {
      createdRequest = request;
      const seen = new Map<string, number>();
      room = new MeetingRoom({
        topic: request.topic,
        members: request.members.map((spec) => {
          const base =
            spec.kind === "acp" ? (spec.kernelId ?? "ext") : spec.role;
          const count = (seen.get(base) ?? 0) + 1;
          seen.set(base, count);
          const name = count === 1 ? base : `${base}-${count}`;
          return {
            id: name,
            name,
            role: spec.role,
            kind: spec.kind,
            kernelId: spec.kernelId,
            kernelName: spec.kind === "acp" ? "External Agent" : undefined,
            branch:
              request.isolate === false
                ? undefined
                : `tnt-meeting/test/${name}`,
          };
        }),
        runner,
        maxRounds: request.maxRounds,
      });
      room.on((event) => listeners.forEach((listener) => listener(event)));
      return launch(() => room!.start());
    },
    say: async (text) => launch(() => room!.hostSay(text)),
    review: async () => launch(() => room!.review()),
    summarize: async () => launch(() => room!.summarize()),
    stop: async (memberId) => {
      if (memberId) room!.stopMember(memberId);
      else room!.stop();
      return state();
    },
    answerPermission: async (requestId, optionId) => {
      room!.resolvePermission(requestId, optionId);
      return state();
    },
    mergePlan: async (memberId) => ({
      memberId,
      branch: `tnt-meeting/test/${memberId}`,
      changedFiles: ["notes.txt"],
      diffStat: " notes.txt | 1 +",
      conflicts: [],
      empty: false,
    }),
    mergeApply: async (memberId, confirmed) => {
      if (!confirmed) throw new Error("needs confirmation");
      return {
        memberId,
        branch: `tnt-meeting/test/${memberId}`,
        changedFiles: ["notes.txt"],
        diffStat: "",
        conflicts: [],
        empty: false,
      };
    },
    processLog: async (memberId) => room?.processLogOf(memberId) ?? null,
    onEvent: (listener) => {
      listeners.add(listener);
      return () => listeners.delete(listener);
    },
  };
  return { client, created: () => createdRequest };
}

function renderPage(client: MeetingClient) {
  return render(
    <MemoryRouter>
      <MeetingPage client={client} />
    </MemoryRouter>,
  );
}

async function createMeeting(topic = "测试议题") {
  const topicInput = await screen.findByPlaceholderText(/成员们要一起解决什么/);
  fireEvent.change(topicInput, { target: { value: topic } });
  fireEvent.click(screen.getByRole("button", { name: "开始组会" }));
}

describe("MeetingPage creation form", () => {
  it("shows the form with real member choices and no simulated members", async () => {
    const { client, created } = roomClient(async (member) => ({
      body: `${member.name}汇报正文\nFINDING: ${member.name}的发现`,
      usage: { tokens: 100, usd: 0.001 },
      processLog: `[tool] ${member.name} ran something\n`,
      sessionId: `s-${member.id}`,
    }));
    renderPage(client);

    expect(await screen.findByText("开组会")).toBeInTheDocument();
    expect(screen.queryByText("模拟成员")).not.toBeInTheDocument();
    // External kernel from the registry is selectable.
    const kindSelects = screen.getAllByLabelText("成员");
    fireEvent.change(kindSelects[1], { target: { value: "acp" } });
    expect(screen.getByText(/External Agent/)).toBeInTheDocument();

    await createMeeting();
    expect(created()).toMatchObject({
      topic: "测试议题",
      isolate: true,
      members: [
        { kind: "native", role: "architect" },
        { kind: "acp", kernelId: "ext-agent" },
      ],
    });
    expect(await screen.findByText("architect汇报正文")).toBeInTheDocument();
    expect(await screen.findByText("ext-agent汇报正文")).toBeInTheDocument();
    expect(
      screen.getAllByText("architect的发现").length,
    ).toBeGreaterThanOrEqual(2);
    expect(screen.getByText(/200 tokens/)).toBeInTheDocument();

    // Avatar opens the process drawer, fetched from the host.
    fireEvent.click(screen.getAllByTitle("查看architect的过程")[0]);
    expect(
      await screen.findByText(/\[tool\] architect ran something/),
    ).toBeInTheDocument();
  });

  it("merge requires preview then explicit confirmation", async () => {
    const { client } = roomClient(async (member) => ({
      body: `${member.name}正文`,
    }));
    renderPage(client);
    await createMeeting();
    await screen.findByText("architect正文");

    const mergeButtons = screen.getAllByRole("button", { name: "合并" });
    fireEvent.click(mergeButtons[0]);
    expect(await screen.findByText(/合并计划/)).toBeInTheDocument();
    expect(screen.getByText("notes.txt")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "确认合并" }));
    expect(await screen.findByText("已合并。")).toBeInTheDocument();
  });
});

describe("MeetingPage room", () => {
  it("permission questions from a member are answered in the panel", async () => {
    const runner: MemberRunner = async (member, _prompt, _signal, context) => {
      const chosen = await context!.requestPermission({
        title: "Write notes.txt",
        options: [
          { id: "allow-once", label: "Allow once", kind: "allow_once" },
          { id: "reject-once", label: "Reject", kind: "reject_once" },
        ],
      });
      return { body: `${member.name}权限结果:${chosen ?? "denied"}` };
    };
    const { client } = roomClient(runner);
    renderPage(client);
    await createMeeting();

    expect(await screen.findAllByText(/权限询问/)).toHaveLength(2);
    for (const button of screen.getAllByRole("button", {
      name: "Allow once",
    })) {
      fireEvent.click(button);
    }
    expect(await screen.findByText(/权限结果:allow-once/)).toBeInTheDocument();
  });

  it("@mention in the host input targets only that member", async () => {
    const calls: string[] = [];
    const runner: MemberRunner = async (member) => {
      calls.push(member.id);
      return { body: `${member.name}正文` };
    };
    const { client } = roomClient(runner);
    renderPage(client);
    await createMeeting();
    await screen.findByText("architect正文");
    calls.length = 0;

    const input = screen.getByLabelText(/主持发言/);
    fireEvent.change(input, { target: { value: "@reviewer 请复核" } });
    fireEvent.click(screen.getByRole("button", { name: /发送/ }));

    await waitFor(() => expect(calls).toEqual(["reviewer"]));
    expect(await screen.findByText(/请复核/)).toBeInTheDocument();
  });

  it("stop-all aborts the meeting and offers a new one", async () => {
    const runner: MemberRunner = (_member, _prompt, signal) =>
      new Promise((_resolve, reject) => {
        signal.addEventListener("abort", () => reject(new Error("aborted")));
      });
    const { client } = roomClient(runner);
    renderPage(client);
    await createMeeting();
    expect(await screen.findByText(/工作中…/)).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: /喊停/ }));
    expect(await screen.findByText("已喊停")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "新组会" })).toBeInTheDocument();
  });
});
