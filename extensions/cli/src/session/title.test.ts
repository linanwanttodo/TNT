import type { Session } from "core/index.js";
import { beforeEach, describe, expect, it, vi } from "vitest";

const describeWithBaseLlmApi = vi.hoisted(() => vi.fn());
vi.mock("core/util/chatDescriber.js", () => ({
  ChatDescriber: { describeWithBaseLlmApi },
}));

import {
  firstUserText,
  generateSessionTitle,
  titleSessionIfUntitled,
} from "./title.js";

const titleUpdates = vi.hoisted(() => vi.fn());
vi.mock("core/session/index.js", () => ({ updateSessionTitle: titleUpdates }));

function makeSession(history: Session["history"], title = "Untitled Session") {
  return { sessionId: "t", title, history } as unknown as Session;
}

beforeEach(() => {
  describeWithBaseLlmApi.mockReset();
  titleUpdates.mockReset();
});

describe("session titles", () => {
  it("uses the describer for an untitled session", async () => {
    describeWithBaseLlmApi.mockResolvedValue("Auth flow map");

    const title = await generateSessionTitle(
      "reply",
      {} as never,
      {} as never,
      "Untitled Session",
    );

    expect(title).toBe("Auth flow map");
    expect(describeWithBaseLlmApi).toHaveBeenCalledTimes(1);
  });

  it("keeps a title the user already has", async () => {
    const title = await generateSessionTitle(
      "reply",
      {} as never,
      {} as never,
      "Existing",
    );

    expect(title).toBeUndefined();
    expect(describeWithBaseLlmApi).not.toHaveBeenCalled();
  });

  it("falls back to the first prompt when the describer fails", async () => {
    describeWithBaseLlmApi.mockRejectedValue(new Error("rate limited"));
    const session = makeSession([
      {
        message: {
          role: "user",
          content:
            "<system-reminder>notes</system-reminder>\n\nfix the login bug",
        },
        contextItems: [],
      },
    ] as Session["history"]);

    const title = await titleSessionIfUntitled({
      session,
      assistantResponse: "reply",
      llmApi: {} as never,
      model: {} as never,
    });

    expect(title).toBe("fix the login bug");
    expect(titleUpdates).toHaveBeenCalledWith("fix the login bug");
  });

  it("reads the first user text without hook notes and skips hidden items", () => {
    expect(
      firstUserText([
        { message: { role: "system", content: "sys" }, contextItems: [] },
        {
          message: { role: "user", content: "hidden prompt" },
          contextItems: [],
          hidden: true,
        },
        { message: { role: "user", content: "do it" }, contextItems: [] },
      ] as Session["history"]),
    ).toBe("do it");
  });

  it("truncates a long fallback to a single line", async () => {
    describeWithBaseLlmApi.mockRejectedValue(new Error("rate limited"));
    const session = makeSession([
      {
        message: {
          role: "user",
          content:
            "please investigate the flaky e2e test that fails on the first run and passes on the second",
        },
        contextItems: [],
      },
    ] as Session["history"]);

    const title = await titleSessionIfUntitled({
      session,
      assistantResponse: "reply",
      llmApi: {} as never,
      model: {} as never,
    });

    expect(title).toBe(
      "please investigate the flaky e2e test that fails on the f...",
    );
    expect(titleUpdates).toHaveBeenCalledWith(title);
  });
});
