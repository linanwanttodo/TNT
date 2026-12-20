import { ChatHistoryItem, ChatMessage, ILLM } from "..";
import { describe, expect, it, vi } from "vitest";
import { HistoryManager } from "./history";
import { compactConversation } from "./conversationCompaction";

function modelReturning(content: string) {
  const captured: ChatMessage[][] = [];
  const chat = vi.fn(async (messages: ChatMessage[]) => {
    captured.push(messages);
    return { role: "assistant", content };
  });
  return {
    captured,
    model: { chat } as unknown as ILLM,
  };
}

function historyManagerFor(history: ChatHistoryItem[]) {
  const session = {
    sessionId: "session-1",
    title: "t",
    workspaceDirectory: "",
    history,
  };
  const save = vi.fn();
  return {
    save,
    manager: {
      load: () => session,
      save,
    } as unknown as HistoryManager,
  };
}

describe("compactConversation", () => {
  it("includes attached context items in the summarization request", async () => {
    const { model, captured } = modelReturning("summary");
    const history: ChatHistoryItem[] = [
      {
        message: { role: "user", content: "Explain this file" },
        contextItems: [
          {
            id: { providerTitle: "file", itemId: "index.ts" },
            name: "index.ts",
            description: "file",
            content: "export const answer = 42;",
            uri: { type: "file", value: "/repo/index.ts" },
          },
        ],
      },
      {
        message: { role: "assistant", content: "It exports the answer." },
        contextItems: [],
      },
    ];
    const { manager } = historyManagerFor(history);

    await compactConversation({
      sessionId: "session-1",
      index: 1,
      historyManager: manager,
      currentModel: model,
    });

    const sent = captured[0];
    expect(sent[0].role).toBe("user");
    const content = String(sent[0].content);
    expect(content).toContain("export const answer = 42;");
    expect(content).toContain("Explain this file");
  });

  it("stores the summary on the target message", async () => {
    const { model } = modelReturning("compacted recap");
    const history: ChatHistoryItem[] = [
      {
        message: { role: "user", content: "first" },
        contextItems: [],
      },
      {
        message: { role: "assistant", content: "second" },
        contextItems: [],
      },
    ];
    const { manager, save } = historyManagerFor(history);

    await compactConversation({
      sessionId: "session-1",
      index: 1,
      historyManager: manager,
      currentModel: model,
    });

    const saved = save.mock.calls[0][0];
    expect(saved.history[1].conversationSummary).toBe("compacted recap");
    expect(saved.history[0].conversationSummary).toBeUndefined();
  });

  it("asks for a text-only structured handoff brief", async () => {
    const { model, captured } = modelReturning("summary");
    const history: ChatHistoryItem[] = [
      { message: { role: "user", content: "first" }, contextItems: [] },
      { message: { role: "assistant", content: "second" }, contextItems: [] },
    ];
    const { manager } = historyManagerFor(history);

    await compactConversation({
      sessionId: "session-1",
      index: 1,
      historyManager: manager,
      currentModel: model,
    });

    const prompt = String(captured[0][captured[0].length - 1].content);
    expect(prompt).toContain("Respond with TEXT ONLY");
    expect(prompt).toContain("1. Goal:");
    expect(prompt).toContain("3. Done:");
    expect(prompt).toContain("5. Pending:");
    expect(prompt).toContain("10. Resume point:");
    expect(prompt).toContain("Preserve exact identifiers verbatim");
    expect(prompt).toContain("Distinguish what was verified");
  });

  it("keeps only the summary block when the model returns analysis", async () => {
    const { model } = modelReturning(
      "<analysis>draft notes</analysis>\n<summary>final recap</summary>",
    );
    const history: ChatHistoryItem[] = [
      { message: { role: "user", content: "first" }, contextItems: [] },
      { message: { role: "assistant", content: "second" }, contextItems: [] },
    ];
    const { manager, save } = historyManagerFor(history);

    await compactConversation({
      sessionId: "session-1",
      index: 1,
      historyManager: manager,
      currentModel: model,
    });

    expect(save.mock.calls[0][0].history[1].conversationSummary).toBe(
      "final recap",
    );
  });
});
