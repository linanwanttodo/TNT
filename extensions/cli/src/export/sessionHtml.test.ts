import { getLocale, setLocale } from "core/i18n/index.js";
import type { ChatHistoryItem, Session, ToolCallState } from "core/index.js";
import { Window } from "happy-dom";
import { afterAll, beforeAll, describe, expect, it } from "vitest";

import { BRANCH_SUMMARY_PREAMBLE } from "../compaction/branchSummary.js";

import {
  renderSessionBody,
  renderSessionHtml,
  textOfContent,
} from "./sessionHtml.js";
import { displayWidth } from "./text.js";

const EXPORTED_AT = new Date("2026-01-02T03:04:05.000Z");

function session(history: ChatHistoryItem[]): Session {
  return {
    sessionId: "11111111-2222-3333-4444-555555555555",
    title: "Demo session",
    workspaceDirectory: "/work/tnt",
    chatModelTitle: "model-x",
    history,
    usage: { totalCost: 0.0123 } as Session["usage"],
  };
}

function userItem(
  text: string,
  extra: Partial<ChatHistoryItem> = {},
): ChatHistoryItem {
  return {
    message: { role: "user", content: text },
    contextItems: [],
    ...extra,
  };
}

function assistantItem(
  content: string,
  toolCallStates?: ToolCallState[],
  reasoning?: string,
): ChatHistoryItem {
  return {
    message: { role: "assistant", content },
    contextItems: [],
    toolCallStates,
    reasoning: reasoning
      ? { active: false, text: reasoning, startAt: 0, endAt: 1 }
      : undefined,
  };
}

function toolState(overrides: Partial<ToolCallState> = {}): ToolCallState {
  return {
    toolCallId: "call-1",
    toolCall: {
      id: "call-1",
      type: "function",
      function: { name: "Read", arguments: "{}" },
    },
    status: "done",
    parsedArgs: { path: "/work/tnt/src/index.ts" },
    output: [
      { content: "line one\nline two", name: "output", description: "" },
    ],
    ...overrides,
  } as ToolCallState;
}

describe("session HTML export", () => {
  const originalLocale = getLocale();

  beforeAll(() => {
    setLocale("en");
  });

  afterAll(() => {
    setLocale(originalLocale);
  });

  it("renders the header with the session facts", () => {
    const body = renderSessionBody(session([userItem("hello")]), {
      exportedAt: EXPORTED_AT,
    });
    expect(body).toContain("<h1>Demo session</h1>");
    expect(body).toContain("/work/tnt");
    expect(body).toContain("model-x");
    expect(body).toContain("2026-01-02T03:04:05.000Z");
    expect(body).toContain("$0.0123");
  });

  it("keeps a snapshot of the page structure", () => {
    const body = renderSessionBody(
      session([
        userItem("Rename the parser"),
        assistantItem(
          "Done. The parser is renamed.",
          [toolState()],
          "Reading the module first.",
        ),
      ]),
      { exportedAt: EXPORTED_AT },
    );
    expect(body).toMatchSnapshot();
  });

  it("escapes markup coming from the transcript", () => {
    const hostile = '<script>alert("x")</script>';
    const sessionWithMarkup = session([
      userItem(hostile),
      assistantItem(`answer ${hostile}`),
      assistantItem("done", [
        toolState({
          output: [{ content: hostile, name: "output", description: "" }],
        }),
      ]),
    ]);
    const html = renderSessionHtml(sessionWithMarkup, {
      exportedAt: EXPORTED_AT,
    });
    const scriptTags = html.match(/<script/g) ?? [];
    // The document's own script is the only one that may exist.
    expect(scriptTags).toHaveLength(1);
    expect(html).not.toContain("<script>alert");
    expect(html).toContain("&lt;script&gt;alert");
  });

  it("marks a branch summary from the tree and hides its preamble", () => {
    const summary: ChatHistoryItem = {
      ...assistantItem(`${BRANCH_SUMMARY_PREAMBLE}We tried a second parser.`),
    };
    (summary as ChatHistoryItem & { messageId?: string }).messageId = "msg-9";
    const body = renderSessionBody(session([summary]), {
      exportedAt: EXPORTED_AT,
      branchSummaryIds: new Set(["msg-9"]),
    });
    expect(body).toContain('class="branch-summary"');
    expect(body).toContain("Branch summary");
    expect(body).toContain("We tried a second parser.");
    expect(body).not.toContain(BRANCH_SUMMARY_PREAMBLE.trim());
  });

  it("still recognises a branch summary without the tree", () => {
    const body = renderSessionBody(
      session([assistantItem(`${BRANCH_SUMMARY_PREAMBLE}Left behind.`)]),
      { exportedAt: EXPORTED_AT },
    );
    expect(body).toContain('class="branch-summary"');
    expect(body).toContain("Left behind.");
  });

  it("draws a compaction as a boundary rather than as assistant speech", () => {
    const body = renderSessionBody(
      session([
        {
          ...assistantItem("summary of the earlier turns"),
          conversationSummary: "summary of the earlier turns",
        },
      ]),
      { exportedAt: EXPORTED_AT },
    );
    expect(body).toContain('class="boundary"');
    expect(body).toContain("Compaction");
  });

  it("drops entries the surfaces never render", () => {
    const body = renderSessionBody(
      session([
        userItem("visible"),
        userItem("harness note", { hidden: true }),
      ]),
      { exportedAt: EXPORTED_AT },
    );
    expect(body).toContain("visible");
    expect(body).not.toContain("harness note");
  });

  it("fills the contents list with the user turns only", () => {
    const body = renderSessionBody(
      session([
        userItem("first question"),
        assistantItem("answer"),
        userItem("second question"),
      ]),
      { exportedAt: EXPORTED_AT },
    );
    const entries = body.match(/<li><a href="#m-\d+">[^<]*<\/a><\/li>/g) ?? [];
    expect(entries).toHaveLength(2);
    expect(entries[0]).toContain("first question");
  });

  it("cuts a CJK contents entry on cells, not code points", () => {
    const long = "这是一段很长的中文提问".repeat(6);
    const body = renderSessionBody(session([userItem(long)]), {
      exportedAt: EXPORTED_AT,
    });
    const match = /<li><a href="#m-0">([^<]*)<\/a><\/li>/.exec(body);
    expect(match).not.toBeNull();
    const label = match?.[1] ?? "";
    expect(label.endsWith("...")).toBe(true);
    expect(displayWidth(label)).toBeLessThanOrEqual(48);
  });

  it("shows attachment parts as placeholders", () => {
    const item = userItem("");
    item.message.content = [
      { type: "text", text: "look at this " },
      { type: "imageUrl", imageUrl: { url: "data:image/png;base64,x" } },
    ];
    expect(textOfContent(item.message.content)).toBe("look at this [Image #1]");
    const body = renderSessionBody(session([item]), {
      exportedAt: EXPORTED_AT,
    });
    expect(body).toContain("[Image #1]");
  });

  it("parses back to the elements the renderer emits, and nothing else", () => {
    const hostile =
      '<img src=x onerror="alert(1)"><iframe src="https://evil.test"></iframe>';
    const item = assistantItem(`a ${hostile} b`, [
      toolState({
        output: [{ content: hostile, name: "output", description: "" }],
      }),
    ]);
    (item as ChatHistoryItem & { messageId?: string }).messageId = "msg-1";
    const html = renderSessionHtml(session([userItem(hostile), item]), {
      exportedAt: EXPORTED_AT,
    });
    const window = new Window();
    window.document.write(html);
    const { document } = window;

    expect(document.querySelectorAll("img")).toHaveLength(0);
    expect(document.querySelectorAll("iframe")).toHaveLength(0);
    const script = [...document.querySelectorAll("script")];
    expect(script).toHaveLength(1);
    expect(script[0].getAttribute("src")).toBeNull();
    const eventAttributes = [...document.querySelectorAll("*")].flatMap(
      (node) =>
        [...node.attributes].filter((attribute) =>
          attribute.name.startsWith("on"),
        ),
    );
    expect(eventAttributes).toHaveLength(0);
    // The hostile text is still readable as text.
    expect(document.body.textContent).toContain("<iframe");
  });

  it("renders a stored tool message as its own result row", () => {
    const item: ChatHistoryItem = {
      message: {
        role: "tool",
        content: "raw \u001b[31mout\u001b[0m",
        toolCallId: "call-1",
      },
      contextItems: [],
    };
    const body = renderSessionBody(session([item]), {
      exportedAt: EXPORTED_AT,
    });
    expect(body).toContain("Tool result");
    expect(body).toContain('<span style="color:#cd3131">out</span>');
  });

  it("renders a system entry as a notice", () => {
    const item: ChatHistoryItem = {
      message: { role: "system", content: "session started" },
      contextItems: [],
    };
    const body = renderSessionBody(session([item]), {
      exportedAt: EXPORTED_AT,
    });
    expect(body).toContain('class="turn system"');
    expect(body).toContain("session started");
  });

  it("loads nothing from the network", () => {
    const html = renderSessionHtml(
      session([userItem("hello"), assistantItem("hi")]),
      { exportedAt: EXPORTED_AT },
    );
    expect(html).not.toMatch(/<script[^>]+src=/i);
    expect(html).not.toMatch(/<link\b/i);
    expect(html).not.toMatch(/@import/i);
    expect(html).not.toMatch(/<img[^>]+src="https?:/i);
    expect(html).toContain("<!DOCTYPE html>");
    expect(html).toContain('<meta name="referrer" content="no-referrer">');
  });
});
