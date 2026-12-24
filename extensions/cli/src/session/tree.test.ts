import type { ChatHistoryItem } from "core/index.js";
import { describe, expect, it } from "vitest";

import {
  abandonedIds,
  collapseAtCompaction,
  parentsOf,
  previewOf,
  SessionTreeTracker,
  treeRows,
  type SessionTreeView,
} from "core/session/tree.js";

function item(
  role: "user" | "assistant" | "system",
  content: string,
  extra: Partial<ChatHistoryItem> = {},
): ChatHistoryItem {
  return { message: { role, content }, contextItems: [], ...extra };
}

function node(
  id: string,
  parentId: string | null,
  role: "user" | "assistant" = "user",
): SessionTreeView["nodes"][number] {
  return {
    id,
    parentId,
    role,
    preview: id,
    timestamp: "",
    compaction: false,
    branchSummary: false,
    hidden: false,
  };
}

describe("previewOf", () => {
  it("collapses whitespace and clips one line", () => {
    expect(previewOf(item("user", "  hello\n world \t"))).toBe("hello world");
    const long = previewOf(item("user", "x".repeat(400)));
    expect(long).toHaveLength(120);
  });

  it("reads the text out of a structured content part", () => {
    const structured = {
      message: {
        role: "user",
        content: [{ type: "text", text: "from a part" }],
      },
      contextItems: [],
    } as unknown as ChatHistoryItem;
    expect(previewOf(structured)).toBe("from a part");
  });

  it("is empty for an item without text", () => {
    expect(previewOf(item("assistant", ""))).toBe("");
  });
});

describe("abandonedIds", () => {
  // root - a - b - d
  //          \ c
  const parents = new Map<string, string | null>([
    ["root", null],
    ["a", "root"],
    ["b", "a"],
    ["c", "a"],
    ["d", "b"],
  ]);

  it("is the stretch between the common ancestor and the entry being left", () => {
    expect(abandonedIds(parents, "d", "c")).toEqual(["b", "d"]);
  });

  it("is empty when moving to an ancestor of where it stands", () => {
    expect(abandonedIds(parents, "d", "a")).toEqual(["b", "d"]);
    expect(abandonedIds(parents, "a", "a")).toEqual([]);
    expect(abandonedIds(parents, "root", "root")).toEqual([]);
  });

  it("is empty when moving to a descendant of where it stands", () => {
    expect(abandonedIds(parents, "b", "d")).toEqual([]);
  });

  it("survives a cycle instead of looping", () => {
    const looped = new Map<string, string | null>([
      ["x", "y"],
      ["y", "x"],
    ]);
    expect(abandonedIds(looped, "x", "z")).toEqual([]);
  });

  it("treats a missing starting position as nothing to leave", () => {
    expect(abandonedIds(parents, null, "c")).toEqual([]);
  });
});

describe("treeRows", () => {
  it("draws each branch with its trunk and marks the current entry", () => {
    const view: SessionTreeView = {
      nodes: [
        node("root", null),
        node("a", "root", "assistant"),
        node("b", "a"),
        node("c", "a"),
      ],
      leafId: "b",
    };
    const rows = treeRows(view);

    expect(rows.map((row) => row.id)).toEqual(["root", "a", "b", "c"]);
    expect(rows.map((row) => row.depth)).toEqual([0, 1, 2, 2]);
    // Every ancestor above these rows is a last child, so no vertical trunk
    // has to be carried down.
    expect(rows.map((row) => row.prefix)).toEqual([
      "└─ ",
      "   └─ ",
      "      ├─ ",
      "      └─ ",
    ]);
    expect(rows.filter((row) => row.current).map((row) => row.id)).toEqual([
      "b",
    ]);
    expect(rows.map((row) => row.hasChildren)).toEqual([
      true,
      true,
      false,
      false,
    ]);
  });

  it("folds hidden entries out and keeps their children attached", () => {
    const view: SessionTreeView = {
      nodes: [
        node("root", null),
        { ...node("harness", "root"), hidden: true },
        node("turn", "harness"),
      ],
      leafId: "turn",
    };
    const rows = treeRows(view);

    expect(rows.map((row) => row.id)).toEqual(["root", "turn"]);
    expect(rows[1].depth).toBe(1);
  });

  it("keeps the log order of siblings", () => {
    const view: SessionTreeView = {
      nodes: [node("root", null), node("z", "root"), node("a", "root")],
      leafId: "a",
    };
    expect(treeRows(view).map((row) => row.id)).toEqual(["root", "z", "a"]);
  });
});

describe("collapseAtCompaction", () => {
  it("drops what the summary covers and keeps the summary", () => {
    const summary = item("assistant", "brief", {
      conversationSummary: "brief",
    });
    const kept = [item("user", "after"), item("assistant", "answer")];
    expect(
      collapseAtCompaction([item("user", "before"), summary, ...kept]),
    ).toEqual([summary, ...kept]);
  });

  it("keeps the whole chain when nothing was compacted", () => {
    const chain = [item("user", "one"), item("assistant", "two")];
    expect(collapseAtCompaction(chain)).toEqual(chain);
  });
});

describe("SessionTreeTracker", () => {
  it("chains records that predate the tree fields", () => {
    const tree = new SessionTreeTracker();
    tree.message("m1", null, item("user", "one"), "t1");
    // A record with no parentId hangs off the current leaf rather than
    // starting a second root.
    tree.message("m2", undefined, item("assistant", "two"), "t2");
    tree.message("m3", undefined, item("user", "three"), "t3");

    expect(tree.pathIds()).toEqual(["m1", "m2", "m3"]);
    expect(tree.leafId).toBe("m3");
    expect(tree.view().nodes.map((n) => n.parentId)).toEqual([
      null,
      "m1",
      "m2",
    ]);
  });

  it("keeps an abandoned branch as nodes the chain no longer shows", () => {
    const tree = new SessionTreeTracker();
    tree.message("m1", null, item("user", "one"), "t1");
    tree.message("m2", "m1", item("assistant", "two"), "t2");
    tree.rewind("m1");
    tree.message("m3", "m1", item("assistant", "two again"), "t3");

    expect(tree.pathIds()).toEqual(["m1", "m3"]);
    expect(tree.size).toBe(3);
    expect(tree.parentOf("m2")).toBe("m1");
    expect(tree.item("m2")?.message.content).toBe("two");
  });

  it("rebuilds the history a checkout names", () => {
    const tree = new SessionTreeTracker();
    tree.message("m1", null, item("user", "one"), "t1");
    tree.message("m2", "m1", item("assistant", "two"), "t2");
    tree.message("m3", "m2", item("user", "three"), "t3");
    tree.checkout("m2");

    expect(tree.leafId).toBe("m2");
    expect(tree.historyAt()?.map((entry) => entry.message.content)).toEqual([
      "one",
      "two",
    ]);
    expect(tree.view().leafId).toBe("m2");
  });

  it("marks the summary a checkout carried", () => {
    const tree = new SessionTreeTracker();
    tree.message("m1", null, item("user", "one"), "t1");
    tree.message("m2", "m1", item("assistant", "brief"), "t2");
    tree.checkout("m2");
    tree.markBranchSummary("m2");

    expect(tree.view().nodes[1].branchSummary).toBe(true);
  });

  it("keeps only previews when items are not asked for", () => {
    const tree = new SessionTreeTracker(false);
    tree.message("m1", null, item("user", "one"), "t1");

    expect(tree.item("m1")).toBeUndefined();
    expect(tree.historyAt()).toBeNull();
    expect(tree.view().nodes[0].preview).toBe("one");
  });

  it("collapses a chain at its compaction summary", () => {
    const tree = new SessionTreeTracker();
    tree.message("m1", null, item("user", "old"), "t1");
    tree.message("m2", "m1", item("assistant", "older"), "t2");
    const summary = item("assistant", "brief", {
      conversationSummary: "brief",
    });
    (summary as ChatHistoryItem & { messageId?: string }).messageId = "m3";
    tree.message("m3", "m2", summary, "t3");

    expect(tree.historyAt()?.map((entry) => entry.message.content)).toEqual([
      "brief",
    ]);
  });

  it("answers parentsOf from a view", () => {
    const view: SessionTreeView = {
      nodes: [node("root", null), node("a", "root")],
      leafId: "a",
    };
    expect(parentsOf(view).get("a")).toBe("root");
  });
});
