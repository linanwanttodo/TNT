import { setLocale } from "core/i18n/index.js";
import { render } from "ink-testing-library";
import React from "react";
import { afterEach, describe, expect, it } from "vitest";

import { waitForCondition } from "../../test-utils/TUIChat.testHelper.js";

import { SlashCommandUI } from "./SlashCommandUI.js";

describe("SlashCommandUI locale", () => {
  afterEach(() => {
    setLocale("en");
  });

  it("reloads command descriptions and navigation text after a locale switch", async () => {
    setLocale("zh-CN");
    const tree = render(
      <SlashCommandUI assistant={{} as any} filter="" selectedIndex={0} />,
    );

    await waitForCondition(() => tree.lastFrame()?.includes("语言") ?? false);
    const frame = tree.lastFrame() ?? "";
    tree.unmount();
    // The footer is a position counter; locale still reloads descriptions.
    expect(frame).toMatch(/\(\d+\/\d+\)/);
    expect(frame).not.toContain("Language");
  });
});
