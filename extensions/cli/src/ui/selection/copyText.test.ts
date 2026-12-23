import { describe, expect, it } from "vitest";

import { countCopiedLines, normalizeCopiedText } from "./copyText.js";

describe("copied selection text", () => {
  it("keeps the text as written when there is no layout in it", () => {
    expect(normalizeCopiedText("a\nb")).toBe("a\nb");
    expect(normalizeCopiedText("const x = 1")).toBe("const x = 1");
  });

  it("drops the trailing blanks a row's padding leaves", () => {
    expect(normalizeCopiedText("first   \nsecond\t\n")).toBe("first\nsecond");
  });

  it("drops blank rows at the edges only", () => {
    expect(normalizeCopiedText("\n\na\n\nb\n\n")).toBe("a\n\nb");
    expect(normalizeCopiedText("\n\n")).toBe("");
  });

  it("removes the gutter the layout puts in front of every row", () => {
    // What a full-width drag over two messages looks like: the second row
    // carries the box padding that the first row never had.
    expect(normalizeCopiedText("plain text\n more of it")).toBe(
      "plain text\nmore of it",
    );
  });

  it("keeps the relative indent a nested block carries", () => {
    const selected = " if (x) {\n      return 1;\n    }";
    expect(normalizeCopiedText(selected)).toBe("if (x) {\n  return 1;\n}");
  });

  it("leaves a single indented line alone", () => {
    expect(normalizeCopiedText("    indented")).toBe("    indented");
  });

  it("counts the copied rows", () => {
    expect(countCopiedLines("")).toBe(0);
    expect(countCopiedLines("one")).toBe(1);
    expect(countCopiedLines("one\ntwo")).toBe(2);
  });
});
