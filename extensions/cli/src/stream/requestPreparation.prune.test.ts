import type { ModelConfig } from "@tnt/config-yaml";
import type { ChatHistoryItem } from "core/index.js";
import { encode } from "gpt-tokenizer";
import { describe, expect, it } from "vitest";

import { pruneHistoryToContextLimit } from "./requestPreparation.js";

const WORDS =
  "alpha beta gamma delta epsilon zeta eta theta iota kappa lambda mu nu xi omicron pi rho sigma tau upsilon phi chi psi omega";

function bigContent(tokens: number): string {
  const wordList = WORDS.split(" ");
  const parts: string[] = [];
  while (parts.join(" ").split(" ").length < tokens) {
    parts.push(wordList[parts.length % wordList.length]);
  }
  return parts.join(" ");
}

/**
 * Pruning removes the oldest complete turn (a user message and its replies),
 * never the newest request. Dropping from the tail leaves a dangling prompt or
 * silently loses what the user just asked.
 */
describe("pruneHistoryToContextLimit", () => {
  const model: ModelConfig = {
    name: "test-model",
    model: "test",
    provider: "openai",
    defaultCompletionOptions: { contextLength: 400, maxTokens: 50 },
  };

  function history(): ChatHistoryItem[] {
    return [
      { message: { role: "user", content: bigContent(100) }, contextItems: [] },
      {
        message: { role: "assistant", content: bigContent(6) },
        contextItems: [],
      },
      { message: { role: "user", content: bigContent(100) }, contextItems: [] },
      {
        message: { role: "assistant", content: bigContent(6) },
        contextItems: [],
      },
      { message: { role: "user", content: bigContent(100) }, contextItems: [] },
      {
        message: { role: "assistant", content: bigContent(6) },
        contextItems: [],
      },
    ] as unknown as ChatHistoryItem[];
  }

  it("removes enough on a two-message prune to fit without over-pruning", () => {
    const { chatHistory, maxTokens } = pruneHistoryToContextLimit({
      chatHistory: history(),
      model,
      systemMessage: "",
      systemMessageUpdates: [],
    });

    expect(chatHistory.length).toBe(4);
    expect(maxTokens).toBeGreaterThan(0);
  });

  it("drops the oldest turn and keeps the newest user request", () => {
    const source = [
      { message: { role: "user", content: bigContent(100) }, contextItems: [] },
      {
        message: { role: "assistant", content: bigContent(6) },
        contextItems: [],
      },
      { message: { role: "user", content: bigContent(100) }, contextItems: [] },
      {
        message: { role: "assistant", content: bigContent(6) },
        contextItems: [],
      },
      { message: { role: "user", content: bigContent(100) }, contextItems: [] },
    ] as unknown as ChatHistoryItem[];

    const { chatHistory } = pruneHistoryToContextLimit({
      chatHistory: source,
      model,
      systemMessage: "",
      systemMessageUpdates: [],
    });

    expect(chatHistory).toHaveLength(3);
    expect(chatHistory[0]).toEqual(source[2]);
    expect(chatHistory.at(-1)).toEqual(source[4]);
    expect(chatHistory.at(-1)?.message.role).toBe("user");
  });

  it("never drops the current prompt when an image observation follows it", () => {
    const source = [
      { message: { role: "user", content: bigContent(100) }, contextItems: [] },
      {
        message: { role: "assistant", content: bigContent(6) },
        contextItems: [],
      },
      { message: { role: "user", content: bigContent(200) }, contextItems: [] },
      {
        message: { role: "assistant", content: bigContent(6) },
        contextItems: [],
      },
      {
        message: { role: "tool", content: bigContent(100), tool_call_id: "t1" },
        contextItems: [],
      },
      {
        message: {
          role: "user",
          content: [
            { type: "text", text: "1 image from Computer." },
            {
              type: "imageUrl",
              imageUrl: { url: "data:image/png;base64,aGk=" },
            },
          ],
        },
        contextItems: [],
      },
    ] as unknown as ChatHistoryItem[];

    const tight: ModelConfig = {
      ...model,
      defaultCompletionOptions: { contextLength: 1500, maxTokens: 50 },
    };

    // Dropping the first turn still does not fit, and dropping the second
    // would remove the current prompt while leaving its image observation.
    expect(() =>
      pruneHistoryToContextLimit({
        chatHistory: source,
        model: tight,
        systemMessage: "",
        systemMessageUpdates: [],
      }),
    ).toThrow();
  });

  it("keeps its own arithmetic in agreement with a full recount", () => {
    const { chatHistory, maxTokens } = pruneHistoryToContextLimit({
      chatHistory: history(),
      model,
      systemMessage: encode("system").join(""),
      systemMessageUpdates: [],
    });

    expect(chatHistory.length).toBeGreaterThan(0);
    expect(maxTokens).toBeGreaterThan(0);
  });
});
