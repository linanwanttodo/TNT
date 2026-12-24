import { setLocale } from "core/i18n/index.js";
import { render } from "ink-testing-library";
import React from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { pressUntil, pressUntilMet } from "../../test-utils/renderPress.js";

import { Selector, type SelectorOption } from "./Selector.js";

beforeEach(() => {
  setLocale("en");
});

const OPTIONS: SelectorOption[] = [
  { id: "add", name: "Add a model..." },
  { id: "gpt-4.1", name: "gpt-4.1", displaySuffix: "  (openai)" },
  { id: "gpt-4o", name: "gpt-4o", displaySuffix: "  (openai)" },
  {
    id: "claude-sonnet",
    name: "claude-sonnet",
    displaySuffix: "  (anthropic)",
  },
];

function renderSelector(
  callbacks: {
    onSelect?: (option: SelectorOption) => void;
    onCancel?: () => void;
    onNavigate?: (index: number) => void;
  } = {},
) {
  const onSelect = vi.fn(callbacks.onSelect);
  const onCancel = vi.fn(callbacks.onCancel);
  const onNavigate = vi.fn(callbacks.onNavigate);
  const tree = render(
    <Selector
      title="Select Model"
      options={OPTIONS}
      selectedIndex={0}
      loading={false}
      error={null}
      searchable
      onSelect={onSelect}
      onCancel={onCancel}
      onNavigate={onNavigate}
    />,
  );
  return { tree, onSelect, onCancel, onNavigate };
}

describe("a searchable selector", () => {
  it("narrows the list as the query is typed", async () => {
    const { tree } = renderSelector();

    expect(tree.lastFrame() ?? "").toContain("claude-sonnet");
    const frame = await pressUntil(
      tree,
      "gpt",
      (next) => !next.includes("claude-sonnet"),
    );

    expect(frame).toContain("gpt-4.1");
    expect(frame).toContain("gpt-4o");
    tree.unmount();
  });

  it("selects the highlighted match, not the option at the old index", async () => {
    const { tree, onSelect } = renderSelector();

    // "gpt-4.1" and "gpt-4o" both match; Down moves to the second, and Enter
    // must take that one even though the parent still says index 0.
    // Wait for the filter to land: "gpt-4o" is already on screen before the
    // query applies, so waiting for it alone lets Down arrive first and move
    // the highlight on the unfiltered list.
    await pressUntil(tree, "gpt", (frame) => !frame.includes("claude-sonnet"));
    await pressUntil(tree, "\u001b[B", (frame) => frame.includes("➤ gpt-4o"));
    await pressUntilMet(tree, "\r", () => onSelect.mock.calls.length > 0);

    expect(onSelect.mock.calls[0]?.[0]).toMatchObject({ id: "gpt-4o" });
    tree.unmount();
  });

  it("says so when nothing matches", async () => {
    const { tree } = renderSelector();

    const frame = await pressUntil(tree, "zzz", (next) =>
      next.includes('No match for "zzz"'),
    );

    expect(frame).toContain('No match for "zzz"');
    tree.unmount();
  });

  it("restores the full list when the query is deleted", async () => {
    const { tree } = renderSelector();

    await pressUntil(tree, "gpt", (frame) => !frame.includes("claude-sonnet"));
    const frame = await pressUntil(tree, "\u007f", (next) =>
      next.includes("claude-sonnet"),
    );

    // One Backspace deletes the whole one-character query.
    expect(frame).toContain("claude-sonnet");
    tree.unmount();
  });

  it("cancels on Escape while a query is held", async () => {
    const { tree, onCancel } = renderSelector();

    await pressUntil(tree, "gpt", (frame) => !frame.includes("claude-sonnet"));
    await pressUntilMet(tree, "\u001b", () => onCancel.mock.calls.length > 0);

    expect(onCancel).toHaveBeenCalledOnce();
    tree.unmount();
  });
});
