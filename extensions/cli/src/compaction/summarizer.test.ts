import type { ModelConfig } from "@tnt/config-yaml";
import type { ChatHistoryItem } from "core/index.js";
import { describe, expect, it } from "vitest";

import { compactChatHistory } from "core/compaction/index.js";

const model = {
  provider: "test",
  model: "test-model",
  defaultCompletionOptions: { contextLength: 2000, maxTokens: 200 },
} as unknown as ModelConfig;

// 400 words is over the retain budget of a 2,000-token window, so the history has
// to be summarized rather than merely split.
const history: ChatHistoryItem[] = [
  {
    message: { role: "user", content: `${"word ".repeat(400)}\n` },
    contextItems: [],
  },
  { message: { role: "assistant", content: "acknowledged" }, contextItems: [] },
];

describe("the summarizer a compaction runs on", () => {
  it("asks for a structured handoff instead of a recap", async () => {
    let sent: ChatHistoryItem[] = [];

    await compactChatHistory(history, model, {} as never, {
      summarize: async ({ history: request }) => {
        sent = request;
        return "brief";
      },
    });

    const instruction = sent.at(-1)?.message.content;
    expect(typeof instruction).toBe("string");
    for (const part of [
      "Goal",
      "User asks",
      "Done",
      "Work in progress",
      "Pending",
      "Files",
      "Decisions",
      "Errors",
      "State",
      "Resume point",
      "Preserve exact identifiers verbatim",
      "Distinguish what was verified",
    ]) {
      expect(instruction).toContain(part);
    }
  });

  it("writes the summary with the function it was given", async () => {
    const result = await compactChatHistory(history, model, {} as never, {
      summarize: async ({ callbacks }) => {
        callbacks.onContent("the summary");
        callbacks.onContentComplete();
        return "the summary";
      },
    });

    expect(result.compactionContent).toBe("the summary");
  });

  it("refuses when nobody gave it a way to summarize", async () => {
    // Before this seam the module reached up into the stream engine for that
    // function, which is how the two groups came to import each other and why a
    // compaction unit test had to boot the service container to run at all.
    await expect(
      compactChatHistory(history, model, {} as never, {}),
    ).rejects.toThrow(/no summarizer/);
  });
});
