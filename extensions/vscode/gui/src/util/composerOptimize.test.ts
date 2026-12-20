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
    const flattened = flattenDraft(doc);
    const { text, placeholderNonce } = flattened;
    expect(text).toBe(
      `fix ⟦${placeholderNonce}:0⟧ see ⟦${placeholderNonce}:1⟧\nplease`,
    );

    const rebuilt = rebuildDraft(
      `Please fix ⟦${placeholderNonce}:0⟧ (see ⟦${placeholderNonce}:1⟧).`,
      flattened,
    );
    expect(rebuilt.content?.[0].content).toEqual([
      { type: "text", text: "Please fix " },
      mention,
      { type: "text", text: " (see " },
      image,
      { type: "text", text: ")." },
    ]);
  });

  it("appends nodes whose placeholder the model dropped instead of losing them", () => {
    const flattened = flattenDraft({
      type: "doc",
      content: [
        {
          type: "paragraph",
          content: [{ type: "text", text: "hi " }, mention],
        },
      ],
    });
    const rebuilt = rebuildDraft("Hello, please help.", flattened);
    const flat = JSON.stringify(rebuilt);
    expect(flat).toContain('"mention"');
    expect(flat).toContain("src/app.ts");
  });

  it("does not duplicate a node when the placeholder repeats", () => {
    const flattened = flattenDraft({
      type: "doc",
      content: [{ type: "paragraph", content: [mention] }],
    });
    const token = `⟦${flattened.placeholderNonce}:0⟧`;
    const rebuilt = rebuildDraft(`${token} and ${token} again`, flattened);
    expect(JSON.stringify(rebuilt).match(/"mention"/g)).toHaveLength(1);
  });

  it("does not consume user-typed placeholder lookalikes as placeholders", () => {
    // The draft literally contains ⟦0⟧ (and a nonce-shaped lookalike);
    // only the placeholder flattenDraft emitted may be substituted.
    const flattened = flattenDraft({
      type: "doc",
      content: [
        {
          type: "paragraph",
          content: [
            { type: "text", text: "keep ⟦0⟧ and ⟦abc123:0⟧ literal, fix " },
            mention,
          ],
        },
      ],
    });
    const token = `⟦${flattened.placeholderNonce}:0⟧`;
    expect(flattened.text).toBe(
      `keep ⟦0⟧ and ⟦abc123:0⟧ literal, fix ${token}`,
    );
    const rebuilt = rebuildDraft(
      `Keep ⟦0⟧ and ⟦abc123:0⟧ literal; please fix ${token}.`,
      flattened,
    );
    expect(rebuilt.content?.[0].content).toEqual([
      { type: "text", text: "Keep ⟦0⟧ and ⟦abc123:0⟧ literal; please fix " },
      mention,
      { type: "text", text: "." },
    ]);
  });
});
