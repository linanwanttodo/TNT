import type { BaseSessionMetadata, ChatHistoryItem } from "core";
import { describe, expect, it } from "vitest";
import {
  changeStatsFromHistory,
  closeTab,
  countRunning,
  ensureTab,
  filterSessions,
  formatSessionAge,
  groupSessions,
  workspaceLabel,
} from "./agentWindowLogic";

const NOW = new Date("2026-12-19T12:00:00").getTime();
const DAY = 86400000;

function session(
  partial: Partial<BaseSessionMetadata> & { sessionId: string },
): BaseSessionMetadata {
  return {
    title: partial.sessionId,
    dateCreated: new Date(NOW).toISOString(),
    workspaceDirectory: "/home/user/project",
    ...partial,
  };
}

describe("filterSessions", () => {
  const sessions = [
    session({ sessionId: "a", title: "Fix auth" }),
    session({ sessionId: "b", title: "Old", archived: true }),
  ];
  it("hides archived unless included", () => {
    expect(
      filterSessions(sessions, { search: "", includeArchived: false }).map(
        (s) => s.sessionId,
      ),
    ).toEqual(["a"]);
    expect(
      filterSessions(sessions, { search: "", includeArchived: true }),
    ).toHaveLength(2);
  });
  it("searches title and workspace", () => {
    expect(
      filterSessions(sessions, { search: "auth", includeArchived: true }),
    ).toHaveLength(1);
    expect(
      filterSessions(sessions, { search: "project", includeArchived: true }),
    ).toHaveLength(2);
  });
});

describe("groupSessions", () => {
  it("puts pinned first, then date groups for one workspace", () => {
    const groups = groupSessions(
      [
        session({
          sessionId: "old",
          dateCreated: new Date(NOW - 40 * DAY).toISOString(),
        }),
        session({ sessionId: "today" }),
        session({
          sessionId: "pin",
          pinned: true,
          dateCreated: new Date(NOW - 40 * DAY).toISOString(),
        }),
        session({
          sessionId: "yesterday",
          dateCreated: new Date(NOW - DAY).toISOString(),
        }),
      ],
      NOW,
    );
    expect(groups.map((g) => g.label)).toEqual([
      "Pinned",
      "Today",
      "Yesterday",
      "Older",
    ]);
    expect(groups[0].sessions[0].sessionId).toBe("pin");
  });

  it("groups by workspace when sessions span repositories", () => {
    const groups = groupSessions(
      [
        session({ sessionId: "a", workspaceDirectory: "/home/user/alpha" }),
        session({
          sessionId: "b",
          workspaceDirectory: "/home/user/beta",
          dateCreated: new Date(NOW - DAY).toISOString(),
        }),
        session({ sessionId: "c", workspaceDirectory: "" }),
      ],
      NOW,
    );
    expect(groups.map((g) => g.label)).toEqual(["alpha", "Home", "beta"]);
  });
});

describe("tabs", () => {
  it("ensureTab appends once", () => {
    expect(ensureTab(["a"], "b")).toEqual(["a", "b"]);
    expect(ensureTab(["a"], "a")).toEqual(["a"]);
  });
  it("closing the active tab activates a neighbor", () => {
    expect(closeTab(["a", "b", "c"], "b", "b")).toEqual({
      tabs: ["a", "c"],
      nextActiveId: "c",
    });
    expect(closeTab(["a", "b"], "b", "b")).toEqual({
      tabs: ["a"],
      nextActiveId: "a",
    });
    expect(closeTab(["a"], "a", "a")).toEqual({
      tabs: [],
      nextActiveId: null,
    });
  });
  it("closing a background tab keeps the active session", () => {
    expect(closeTab(["a", "b"], "a", "b")).toEqual({
      tabs: ["b"],
      nextActiveId: null,
    });
  });
});

describe("run status helpers", () => {
  it("counts only running sessions", () => {
    expect(
      countRunning({
        a: { status: "running", updatedAt: 1 },
        b: { status: "failed", updatedAt: 1 },
        c: { status: "running", updatedAt: 1 },
      }),
    ).toBe(2);
  });
  it("formats ages compactly", () => {
    expect(formatSessionAge(new Date(NOW - 9 * DAY).toISOString(), NOW)).toBe(
      "9d",
    );
    expect(
      formatSessionAge(new Date(NOW - 3 * 3600000).toISOString(), NOW),
    ).toBe("3h");
    expect(formatSessionAge(new Date(NOW).toISOString(), NOW)).toBe("now");
  });
  it("labels workspaces by folder name", () => {
    expect(workspaceLabel("/home/user/project/")).toBe("project");
    expect(workspaceLabel("file:///home/user/project")).toBe("project");
    expect(workspaceLabel("")).toBe("Home");
  });
});

describe("change statistics", () => {
  function item(
    role: "user" | "assistant",
    toolCallStates?: unknown[],
  ): ChatHistoryItem {
    return {
      message: { role, content: "" },
      contextItems: [],
      toolCallStates,
    } as ChatHistoryItem;
  }
  function edit(name: string, parsedArgs: unknown, status = "done") {
    return {
      toolCallId: name,
      toolCall: {
        id: name,
        type: "function",
        function: { name, arguments: "{}" },
      },
      status,
      parsedArgs,
    };
  }

  it("counts last turn vs whole session, done edits only", () => {
    const history = [
      item("user"),
      item("assistant", [
        edit("create_new_file", { filepath: "a.ts", contents: "1\n2\n3\n" }),
      ]),
      item("user"),
      item("assistant", [
        edit("single_find_and_replace", {
          filepath: "a.ts",
          old_string: "x\n",
          new_string: "y\nz\n",
        }),
        edit("multi_edit", {
          filepath: "b.ts",
          edits: [{ old_string: "1\n2\n", new_string: "1\n" }],
        }),
        edit(
          "single_find_and_replace",
          { filepath: "c.ts", old_string: "a", new_string: "b" },
          "errored",
        ),
        edit("read_file", { filepath: "d.ts" }),
      ]),
    ];
    const stats = changeStatsFromHistory(history);
    expect(stats.lastTurn).toEqual({
      fileCount: 2,
      additions: 2,
      deletions: 2,
      files: ["a.ts", "b.ts"],
    });
    expect(stats.session.fileCount).toBe(2);
    expect(stats.session.additions).toBe(5);
    expect(stats.session.deletions).toBe(2);
  });
});
