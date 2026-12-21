import { describe, expect, it } from "vitest";
import { plainTextNodes } from "./plainTextInsert";

describe("plainTextNodes", () => {
  it("keeps markup-looking text as literal text nodes", () => {
    expect(plainTextNodes("use <script>alert(1)</script> & <b>x</b>")).toEqual([
      { type: "text", text: "use <script>alert(1)</script> & <b>x</b>" },
    ]);
  });

  it("turns newlines into paragraph breaks", () => {
    expect(plainTextNodes("one\n\ntwo")).toEqual([
      { type: "text", text: "one" },
      { type: "paragraph" },
      { type: "paragraph", content: [{ type: "text", text: "two" }] },
    ]);
  });

  it("returns no nodes for empty text", () => {
    expect(plainTextNodes("")).toEqual([]);
  });
});
