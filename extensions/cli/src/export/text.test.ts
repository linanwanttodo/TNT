import { describe, expect, it } from "vitest";

import {
  displayWidth,
  escapeHtml,
  singleLine,
  splitLines,
  truncateToWidth,
} from "./text.js";

describe("escapeHtml", () => {
  it("escapes every character that could open markup", () => {
    expect(escapeHtml("<img src=\"x\" onerror='y'>&")).toBe(
      "&lt;img src=&quot;x&quot; onerror=&#39;y&#39;&gt;&amp;",
    );
  });

  it("leaves ordinary text and newlines alone", () => {
    expect(escapeHtml("read src/a.ts\nok")).toBe("read src/a.ts\nok");
  });
});

describe("displayWidth", () => {
  it("counts a CJK character as two cells", () => {
    expect(displayWidth("ab")).toBe(2);
    expect(displayWidth("字号")).toBe(4);
    expect(displayWidth("a字")).toBe(3);
  });
});

describe("truncateToWidth", () => {
  it("keeps text that already fits", () => {
    expect(truncateToWidth("hello", 10)).toBe("hello");
  });

  it("cuts ASCII on the column budget and marks the cut", () => {
    expect(truncateToWidth("abcdefghij", 8)).toBe("abcde...");
  });

  it("cuts CJK on cells rather than code points", () => {
    const text = "字号字号字号";
    expect(displayWidth(text)).toBe(12);
    expect(truncateToWidth(text, 8)).toBe("字号...");
  });

  it("never returns more than the requested columns", () => {
    const text = "这是一段很长的中文标题用于测试截断行为";
    for (let columns = 1; columns <= 20; columns += 1) {
      expect(displayWidth(truncateToWidth(text, columns))).toBeLessThanOrEqual(
        columns,
      );
    }
  });

  it("does not add a marker when there is no room for one", () => {
    expect(truncateToWidth("abcdef", 3)).toBe("abc");
    expect(truncateToWidth("abcdef", 0)).toBe("");
  });
});

describe("splitLines", () => {
  it("accepts every newline convention and drops one trailing empty line", () => {
    expect(splitLines("a\r\nb\rc\nd\n")).toEqual(["a", "b", "c", "d"]);
    expect(splitLines("")).toEqual([""]);
  });
});

describe("singleLine", () => {
  it("collapses whitespace runs and trims", () => {
    expect(singleLine("  read\n the \t file  ")).toBe("read the file");
  });
});
