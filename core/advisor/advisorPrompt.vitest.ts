import { describe, expect, it } from "vitest";

import type { ChatHistoryItem } from "../index.js";

import {
  ADVISOR_TRANSCRIPT_LIMITS,
  advisorUserText,
  buildAdvisorMessages,
  buildAdvisorTranscript,
  lastUserTask,
} from "./advisorPrompt.js";

function item(message: Record<string, unknown>): ChatHistoryItem {
  return { message, contextItems: [] } as unknown as ChatHistoryItem;
}

describe("buildAdvisorTranscript", () => {
  it("renders the user, assistant and tool turns in order", () => {
    const transcript = buildAdvisorTranscript([
      item({ role: "system", content: "You are TNT." }),
      item({ role: "user", content: "Fix the failing test" }),
      item({
        role: "assistant",
        content: "Running it.",
        toolCalls: [
          {
            id: "call-1",
            type: "function",
            function: { name: "Bash", arguments: '{"command":"npm test"}' },
          },
        ],
      }),
      item({ role: "tool", content: "1 failed", toolCallId: "call-1" }),
    ]);

    expect(transcript).toContain("user: Fix the failing test");
    expect(transcript).toContain("assistant: Running it. | calls Bash(");
    expect(transcript).toContain("tool result: 1 failed");
    expect(transcript.indexOf("Fix the failing test")).toBeLessThan(
      transcript.indexOf("tool result: 1 failed"),
    );
  });

  it("renders text parts from a multi-part message", () => {
    const transcript = buildAdvisorTranscript([
      item({
        role: "user",
        content: [
          { type: "text", text: "Read the file" },
          { type: "imageUrl", imageUrl: { url: "data:image/png;base64,AA" } },
        ],
      }),
    ]);

    expect(transcript).toContain("user: Read the file");
    expect(transcript).not.toContain("data:image");
  });

  it("skips items with nothing to say", () => {
    const transcript = buildAdvisorTranscript([
      item({ role: "user", content: "   " }),
      item({ role: "assistant", content: "" }),
    ]);

    expect(transcript).toBe("(no earlier turns)");
  });

  it("keeps only the newest items within the limit", () => {
    const history = Array.from({ length: 40 }, (_, index) =>
      item({ role: "user", content: `turn-${index}` }),
    );

    const transcript = buildAdvisorTranscript(history);
    const lines = transcript.split("\n");

    expect(lines).toHaveLength(ADVISOR_TRANSCRIPT_LIMITS.maxItems);
    expect(lines[0]).toContain("turn-16");
    expect(lines[lines.length - 1]).toContain("turn-39");
  });

  it("caps a single long item and marks the cut", () => {
    const transcript = buildAdvisorTranscript([
      item({ role: "tool", content: "x".repeat(5000) }),
    ]);

    expect(transcript.length).toBeLessThanOrEqual(
      ADVISOR_TRANSCRIPT_LIMITS.maxCharsPerItem + "tool result: ".length + 3,
    );
    expect(transcript.endsWith("...")).toBe(true);
  });
});

describe("advisorUserText", () => {
  it("strips the harness notes a turn is served with", () => {
    const text = advisorUserText(
      item({
        role: "user",
        content:
          "<system-reminder>\nCurrent time: 00:00\n</system-reminder>\n\nFix the build",
      }),
    );

    expect(text).toBe("Fix the build");
  });

  it("prefers the text the user typed when the item carries it", () => {
    const historyItem = {
      message: { role: "user", content: "served prompt" },
      userText: "typed prompt",
      contextItems: [],
    } as unknown as ChatHistoryItem;

    expect(advisorUserText(historyItem)).toBe("typed prompt");
  });

  it("skips a message that was nothing but notes", () => {
    const text = advisorUserText(
      item({
        role: "user",
        content: "<system-reminder>only a note</system-reminder>",
      }),
    );

    expect(text).toBe("");
  });
});

describe("lastUserTask", () => {
  it("returns the words of the newest user message", () => {
    expect(
      lastUserTask([
        item({ role: "user", content: "first" }),
        item({ role: "assistant", content: "ok" }),
        item({
          role: "user",
          content: "<system-reminder>clock</system-reminder>\n\nsecond",
        }),
      ]),
    ).toBe("second");
  });

  it("skips a harness-only reminder when it is the newest user item", () => {
    expect(
      lastUserTask([
        item({ role: "user", content: "Review the diff" }),
        item({
          role: "user",
          content: "<system-reminder>Current time</system-reminder>",
        }),
      ]),
    ).toBe("Review the diff");
  });

  it("answers empty when the conversation has no user message", () => {
    expect(lastUserTask([item({ role: "system", content: "rules" })])).toBe("");
  });
});

describe("buildAdvisorMessages", () => {
  it("puts the task ahead of the transcript when there is one", () => {
    const { system, user } = buildAdvisorMessages({
      transcript: "user: hi",
      task: "Make the build pass",
    });

    expect(system).toContain("strict JSON");
    expect(user.startsWith("The task the agent is working on:")).toBe(true);
    expect(user).toContain("Make the build pass");
    expect(user).toContain("Transcript:\nuser: hi");
  });

  it("asks for a review of the transcript alone without a task", () => {
    const { user } = buildAdvisorMessages({ transcript: "user: hi" });

    expect(user).toBe("Transcript:\nuser: hi");
  });
});
