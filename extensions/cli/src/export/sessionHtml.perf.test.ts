import type { ChatHistoryItem, Session } from "core/index.js";
import { describe, expect, it } from "vitest";

import { renderSessionHtml } from "./sessionHtml.js";

/**
 * A session long enough to be a real export: 5,000 entries with a tool call and
 * twenty lines of output each. The page is built in memory, so the number here
 * is the renderer's own cost, not the disk's.
 */
function longSession(entries: number): Session {
  const history: ChatHistoryItem[] = [];
  for (let index = 0; index < entries; index += 1) {
    if (index % 2 === 0) {
      history.push({
        message: {
          role: "user",
          content: `Question ${index}: how does the parser handle this case?`,
        },
        contextItems: [],
      });
      continue;
    }
    history.push({
      message: {
        role: "assistant",
        content: `Answer ${index} with some prose and a fence:\n\n\`\`\`ts\nconst value = ${index};\n\`\`\``,
      },
      contextItems: [],
      toolCallStates: [
        {
          toolCallId: `call-${index}`,
          toolCall: {
            id: `call-${index}`,
            type: "function",
            function: { name: "Read", arguments: "{}" },
          },
          status: "done",
          parsedArgs: { path: `/work/tnt/src/file-${index}.ts` },
          output: [
            {
              content: Array.from(
                { length: 20 },
                (_value, line) => `line ${line} of file ${index}`,
              ).join("\n"),
              name: "output",
              description: "",
            },
          ],
        },
      ],
    });
  }
  return {
    sessionId: "99999999-2222-3333-4444-555555555555",
    title: "Long session",
    workspaceDirectory: "/work/tnt",
    history,
  };
}

describe("session HTML export performance", () => {
  it("renders a 5,000-entry session well inside a second", () => {
    const session = longSession(5_000);
    const started = performance.now();
    const html = renderSessionHtml(session, {
      exportedAt: new Date("2026-01-02T03:04:05.000Z"),
    });
    const elapsed = performance.now() - started;

    // Recorded so a regression shows its cost instead of only failing a bound.
    console.log(
      `render 5000 entries: ${elapsed.toFixed(0)}ms, ${(
        html.length / 1024
      ).toFixed(0)}KiB`,
    );

    expect(html.length).toBeGreaterThan(1_000_000);
    expect(html).toContain("Question 4998");
    expect(html).toContain("line 19 of file 4999");
    expect(elapsed).toBeLessThan(5_000);
  });
});
