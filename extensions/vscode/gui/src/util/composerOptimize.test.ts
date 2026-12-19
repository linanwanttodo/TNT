import { describe, expect, it } from "vitest";
import { flattenDraft, rebuildDraft } from "./composerOptimize";

const mention = {
  type: "mention",
  attrs: { id: "src/app.ts", label: "@src/app.ts" },
};
const image = { type: "image", attrs: { src: "data:image/png;base64,x" } };

describe("composerOptimize draft round-trip", () => {
  it("flattens mentions/images to placeholders and rebuilds them in place", () => {
    const doc = {
      type: "doc",
      content: [
        {
          type: "paragraph",
          content: [
            { type: "text", text: "fix " },
            mention,
            { type: "text", text: " see " },
            image,
          ],
        },
        { type: "paragraph", content: [{ type: "text", text: "please" }] },
      ],
    };
    const { text, preserved } = flattenDraft(doc);
    expect(text).toBe("fix ⟦0⟧ see ⟦1⟧\nplease");

    const rebuilt = rebuildDraft("Please fix ⟦0⟧ (see ⟦1⟧).", preserved);
    expect(rebuilt.content?.[0].content).toEqual([
      { type: "text", text: "Please fix " },
      mention,
      { type: "text", text: " (see " },
      image,
      { type: "text", text: ")." },
    ]);
  });

  it("appends nodes whose placeholder the model dropped instead of losing them", () => {
    const { preserved } = flattenDraft({
      type: "doc",
      content: [
        { type: "paragraph", content: [{ type: "text", text: "hi " }, mention] },
      ],
    });
    const rebuilt = rebuildDraft("Hello, please help.", preserved);
    const flat = JSON.stringify(rebuilt);
    expect(flat).toContain('"mention"');
    expect(flat).toContain("src/app.ts");
  });

  it("does not duplicate a node when the placeholder repeats", () => {
    const { preserved } = flattenDraft({
      type: "doc",
      content: [{ type: "paragraph", content: [mention] }],
    });
    const rebuilt = rebuildDraft("⟦0⟧ and ⟦0⟧ again", preserved);
    expect(JSON.stringify(rebuilt).match(/"mention"/g)).toHaveLength(1);
  });
});
