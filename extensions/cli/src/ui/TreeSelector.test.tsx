import { render } from "ink-testing-library";
import React from "react";
import { describe, expect, it, vi } from "vitest";

import {
  pressUntil,
  pressUntilMet,
  until,
} from "../../test-utils/renderPress.js";
import type { SessionTreeView } from "core/session/tree.js";

import { symbols } from "./symbols.js";
import { TreeSelector } from "./TreeSelector.js";

function node(
  id: string,
  parentId: string | null,
  overrides: Partial<SessionTreeView["nodes"][number]> = {},
): SessionTreeView["nodes"][number] {
  return {
    id,
    parentId,
    role: "user",
    preview: `preview ${id}`,
    timestamp: "",
    compaction: false,
    branchSummary: false,
    hidden: false,
    ...overrides,
  };
}

const view: SessionTreeView = {
  nodes: [
    node("root", null, { preview: "first question" }),
    node("a1", "root", { role: "assistant", preview: "first answer" }),
    node("a2", "a1", { preview: "follow-up" }),
    node("b1", "root", { role: "assistant", preview: "the other answer" }),
  ],
  leafId: "a2",
};

/** The frame once the cursor sits on the entry the conversation is on. */
function cursorOnCurrent(frame: string): boolean {
  const marker = symbols().selected;
  const line = frame.split("\n").find((row) => row.includes("(current)"));
  return line !== undefined && line.includes(marker);
}

function renderTree(
  onSelect = vi.fn(async () => {}),
  onExit = vi.fn(),
  tree = view,
) {
  const rendered = render(
    <TreeSelector onExit={onExit} onSelect={onSelect} loadTree={() => tree} />,
  );
  return { rendered, onSelect, onExit };
}

describe("TreeSelector", () => {
  it("draws every entry of the session, marking the current one", async () => {
    const { rendered } = renderTree();
    const frame = await pressUntil(rendered, "", (text) =>
      text.includes("first question"),
    );

    expect(frame).toContain("Session tree");
    expect(frame).toContain("first answer");
    expect(frame).toContain("follow-up");
    expect(frame).toContain("the other answer");
    expect(frame).toContain("(current)");
    rendered.unmount();
  });

  it("labels a compaction and a branch summary apart from turns", async () => {
    const labelled: SessionTreeView = {
      nodes: [
        node("root", null, { compaction: true, role: "assistant" }),
        node("b", "root", { branchSummary: true, role: "assistant" }),
      ],
      leafId: "b",
    };
    const { rendered } = renderTree(
      vi.fn(async () => {}),
      vi.fn(),
      labelled,
    );
    const frame = await pressUntil(rendered, "", (text) =>
      text.includes("branch summary"),
    );

    expect(frame).toContain("compaction summary");
    rendered.unmount();
  });

  it("continues from the selected entry on Enter", async () => {
    const { rendered, onSelect } = renderTree();
    await pressUntil(rendered, "", cursorOnCurrent);

    // The selection starts on the current entry.
    await pressUntilMet(rendered, "\r", () => onSelect.mock.calls.length > 0);
    expect(onSelect).toHaveBeenCalledWith("a2", "switch");
    rendered.unmount();
  });

  it("moves the cursor with the arrow keys before continuing", async () => {
    const { rendered, onSelect } = renderTree();
    await pressUntil(rendered, "", cursorOnCurrent);

    const marker = symbols().selected;
    const line = (frame: string) =>
      frame.split("\n").find((row) => row.includes("the other answer")) ?? "";
    // Down from the current entry lands on the sibling answer.
    await pressUntil(rendered, "\u001b[B", (frame) =>
      line(frame).includes(marker),
    );

    await pressUntilMet(rendered, "\r", () => onSelect.mock.calls.length > 0);
    expect(onSelect).toHaveBeenCalledWith("b1", "switch");
    rendered.unmount();
  });

  it("derives from the selected entry on d", async () => {
    const { rendered, onSelect } = renderTree();
    await pressUntil(rendered, "", cursorOnCurrent);

    await pressUntilMet(rendered, "d", () => onSelect.mock.calls.length > 0);
    expect(onSelect).toHaveBeenCalledWith("a2", "derive");
    rendered.unmount();
  });

  it("closes on Escape", async () => {
    const { rendered, onExit } = renderTree();
    await pressUntil(rendered, "", (text) => text.includes("Session tree"));

    await pressUntilMet(rendered, "\u001b", () => onExit.mock.calls.length > 0);
    expect(onExit).toHaveBeenCalled();
    rendered.unmount();
  });

  it("says the session has no entries instead of drawing an empty tree", async () => {
    const empty: SessionTreeView = { nodes: [], leafId: null };
    const { rendered } = renderTree(
      vi.fn(async () => {}),
      vi.fn(),
      empty,
    );
    await until(() => (rendered.lastFrame() ?? "").includes("no entries"));
    expect(rendered.lastFrame()).toContain("no entries");
    rendered.unmount();
  });

  it("keeps a tree that could not be read from breaking the screen", async () => {
    const rendered = render(
      <TreeSelector
        onExit={vi.fn()}
        onSelect={vi.fn(async () => {})}
        loadTree={() => {
          throw new Error("transcript is gone");
        }}
      />,
    );
    await until(() => (rendered.lastFrame() ?? "").includes("no entries"));
    expect(rendered.lastFrame()).toContain("no entries");
    rendered.unmount();
  });
});
