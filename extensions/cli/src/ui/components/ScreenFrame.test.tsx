import { Text } from "ink";
import { render } from "ink-testing-library";
import React from "react";
import { describe, expect, it } from "vitest";

import { ScreenFrame, useTerminalSize } from "./ScreenFrame.js";

function SizeProbe() {
  const { columns, rows } = useTerminalSize();
  return <Text>{`${columns}x${rows}`}</Text>;
}

describe("ScreenFrame", () => {
  it("renders its body and footer inside the rounded frame", () => {
    const tree = render(
      <ScreenFrame footer={<Text>footer</Text>}>
        <SizeProbe />
      </ScreenFrame>,
    );
    try {
      const frame = tree.lastFrame() ?? "";
      expect(frame).toContain("x");
      expect(frame).toContain("footer");
      expect(frame).toContain("╭");
      expect(frame).toContain("╰");
    } finally {
      tree.unmount();
    }
  });
});
