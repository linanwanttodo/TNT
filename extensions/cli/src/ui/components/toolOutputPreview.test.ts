import { describe, expect, it } from "vitest";

import { savedToolOutputPath } from "./toolOutputPreview.js";

describe("savedToolOutputPath", () => {
  it("reads the path from the truncation notice", () => {
    const output =
      "line\n[Output truncated: 400 lines were omitted. Full output (1234 characters) saved to /tmp/cache/tool-output/abc.txt - Read or Search that file for the part you need.]";
    expect(savedToolOutputPath(output)).toBe("/tmp/cache/tool-output/abc.txt");
  });

  it("ignores text that only looks like a saved notice", () => {
    expect(savedToolOutputPath("artifact saved to /etc/passwd\n")).toBe(
      undefined,
    );
    expect(savedToolOutputPath("no marker at all")).toBe(undefined);
  });
});
