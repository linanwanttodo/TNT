import type { ModelConfig } from "@tnt/config-yaml";
import type { ChatHistoryItem } from "core/index.js";
import { COMPACTION_PROMPT } from "core/util/compactionPrompt.js";
import { describe, expect, it } from "vitest";

import {
  BRANCH_SUMMARY_PREAMBLE,
  branchSummaryItem,
  branchSummaryPrompt,
  summarizeBranch,
} from "./branchSummary.js";

const model = {
  provider: "test",
  model: "test-model",
  defaultCompletionOptions: { contextLength: 2000, maxTokens: 200 },
} as unknown as ModelConfig;

function user(text: string): ChatHistoryItem {
  return { message: { role: "user", content: text }, contextItems: [] };
}

function assistant(text: string): ChatHistoryItem {
  return { message: { role: "assistant", content: text }, contextItems: [] };
}

describe("the branch summary prompt", () => {
  it("reuses the compaction brief and says what the text above is", () => {
    const prompt = branchSummaryPrompt();
    expect(prompt).toContain("branch it is leaving");
    expect(prompt.endsWith(COMPACTION_PROMPT)).toBe(true);
    for (const part of ["Goal", "User asks", "Files", "Resume point"]) {
      expect(prompt).toContain(part);
    }
  });
});

describe("summarizeBranch", () => {
  it("asks the summarizer with the abandoned turns, oldest first", async () => {
    let sent: ChatHistoryItem[] = [];
    const content = await summarizeBranch({
      items: [user("first ask"), assistant("first answer")],
      model,
      llmApi: {} as never,
      summarize: async ({ history }) => {
        sent = history;
        return "brief";
      },
    });

    expect(content).toBe("brief");
    expect(sent).toHaveLength(3);
    expect(sent[0].message.content).toBe("first ask");
    expect(sent[2].message.content).toBe(branchSummaryPrompt());
    expect(sent[2].message.role).toBe("user");
  });

  it("drops the oldest turns when the branch is longer than the window", async () => {
    const items: ChatHistoryItem[] = [];
    for (let index = 0; index < 12; index += 1) {
      items.push(
        index % 2 === 0
          ? user(`old question ${index} ${"word ".repeat(200)}`)
          : assistant(`old answer ${index}`),
      );
    }
    items.push(user("the last thing asked"));

    let sent: ChatHistoryItem[] = [];
    await summarizeBranch({
      items,
      model,
      llmApi: {} as never,
      summarize: async ({ history }) => {
        sent = history;
        // The instruction is the last item; everything before it is context.
        expect(history.length).toBeLessThan(items.length + 1);
        expect(history[history.length - 2].message.content).toBe(
          "the last thing asked",
        );
        return "brief";
      },
    });

    expect(sent.length).toBeGreaterThan(1);
  });

  it("refuses an empty summary instead of storing one", async () => {
    await expect(
      summarizeBranch({
        items: [user("ask")],
        model,
        llmApi: {} as never,
        summarize: async () => "   ",
      }),
    ).rejects.toThrow(/empty/i);
  });
});

describe("branchSummaryItem", () => {
  it("reads as a note about the branch, not as an answer", () => {
    const item = branchSummaryItem("  what happened\n");
    expect(item.message.role).toBe("assistant");
    expect(item.message.content).toBe(
      `${BRANCH_SUMMARY_PREAMBLE}what happened`,
    );
    expect(item.contextItems).toEqual([]);
  });
});
