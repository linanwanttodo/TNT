import type { ChatHistoryItem } from "core/index.js";
import { beforeEach, describe, expect, it, vi } from "vitest";

const chatHistoryService = vi.hoisted(() => ({
  isReady: vi.fn(() => true),
  addAssistantMessage: vi.fn(),
}));

vi.mock("core/engine/context.js", () => ({
  registerDefaultEngineServices: () => {},
  engineServices: () => ({ chatHistory: chatHistoryService }),
}));

import { handleToolCalls } from "core/stream/handleToolCalls.js";

function history(): ChatHistoryItem[] {
  return [
    { message: { role: "user", content: "ask" }, contextItems: [] },
  ] as ChatHistoryItem[];
}

describe("a compaction round's answer", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    chatHistoryService.isReady.mockReturnValue(true);
  });

  it("stays out of the session history", async () => {
    const local = history();
    await handleToolCalls({
      toolCalls: [],
      chatHistory: local,
      content: "the brief",
      callbacks: undefined,
      isHeadless: true,
      isCompacting: true,
    });

    // The caller installs this summary itself; committing it as well would put
    // a second copy in the transcript as a message nothing shows.
    expect(chatHistoryService.addAssistantMessage).not.toHaveBeenCalled();
    expect(local.map((item) => item.message.content)).toEqual([
      "ask",
      "the brief",
    ]);
  });

  it("is still committed by an ordinary turn", async () => {
    await handleToolCalls({
      toolCalls: [],
      chatHistory: history(),
      content: "the answer",
      callbacks: undefined,
      isHeadless: true,
    });

    expect(chatHistoryService.addAssistantMessage).toHaveBeenCalledWith(
      "the answer",
      undefined,
      undefined,
      undefined,
    );
  });
});
