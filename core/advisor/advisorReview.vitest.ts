import { describe, expect, it, vi } from "vitest";

import type { ChatHistoryItem } from "../index.js";

import type { AdvisorLlmPort } from "./advisorReview.js";
import { runAdvisorReview } from "./advisorReview.js";
import type { AdvisorNote } from "./advisorPrompt.js";

const history = [
  {
    message: { role: "user", content: "Make the build pass" },
    contextItems: [],
  },
] as unknown as ChatHistoryItem[];

function answer(content: string): AdvisorLlmPort {
  return {
    chatCompletionNonStream: vi
      .fn()
      .mockResolvedValue({ choices: [{ message: { content } }] }),
  };
}

describe("runAdvisorReview", () => {
  it("returns the notes a strict JSON answer carries", async () => {
    const llmApi = answer(
      JSON.stringify({
        notes: [{ severity: "concern", note: "The Linux path was never run." }],
      }),
    );

    const result = await runAdvisorReview({
      llmApi,
      model: "reviewer-1",
      history,
      task: "Make the build pass",
    });

    expect(result.reason).toBeUndefined();
    expect(result.notes).toEqual([
      { severity: "concern", note: "The Linux path was never run." },
    ]);
    expect(result.text).toContain('<advisory severity="concern"');
    expect(result.text).toContain("The Linux path was never run.");

    const request = (llmApi.chatCompletionNonStream as ReturnType<typeof vi.fn>)
      .mock.calls[0];
    expect(request[0].model).toBe("reviewer-1");
    expect(request[0].messages[0].role).toBe("system");
    expect(request[0].messages[1].content).toContain("Make the build pass");
  });

  it("reads the answer when the model wraps it in prose", async () => {
    const llmApi = answer(
      'Here is my review:\n{"notes":[{"severity":"nit","note":"Rename the helper."}]}\nDone.',
    );

    const result = await runAdvisorReview({
      llmApi,
      model: "reviewer-1",
      history,
    });

    expect(result.notes).toEqual([
      { severity: "nit", note: "Rename the helper." },
    ]);
  });

  it("coerces an unknown severity to nit rather than dropping the finding", async () => {
    const llmApi = answer(
      JSON.stringify({
        notes: [{ severity: "critical", note: "The lock is unlocked twice." }],
      }),
    );

    const result = await runAdvisorReview({
      llmApi,
      model: "reviewer-1",
      history,
    });

    expect(result.notes).toEqual([
      { severity: "nit", note: "The lock is unlocked twice." },
    ]);
  });

  it("drops a note that repeats one already delivered", async () => {
    const delivered: AdvisorNote[] = [
      { severity: "blocker", note: "The lock is unlocked twice." },
    ];
    const llmApi = answer(
      JSON.stringify({
        notes: [{ severity: "nit", note: "The lock is unlocked twice." }],
      }),
    );

    const result = await runAdvisorReview({
      llmApi,
      model: "reviewer-1",
      history,
      delivered,
    });

    expect(result.notes).toEqual([]);
    expect(result.text).toBe("");
    expect(result.reason).toBe("nothingToSay");
  });

  it("treats an empty review as a valid answer, not a failure", async () => {
    const llmApi = answer('{"notes":[]}');

    const result = await runAdvisorReview({
      llmApi,
      model: "reviewer-1",
      history,
    });

    expect(result.notes).toEqual([]);
    expect(result.reason).toBe("nothingToSay");
  });

  it("fails open when the reviewer answers outside the contract", async () => {
    for (const content of ["not json at all", '{"notes":"none"}', "{}"]) {
      const result = await runAdvisorReview({
        llmApi: answer(content),
        model: "reviewer-1",
        history,
      });

      expect(result.reason, content).toBe("noUsableAnswer");
      expect(result.notes).toEqual([]);
    }
  });

  it("fails open when the reviewer call rejects", async () => {
    const llmApi: AdvisorLlmPort = {
      chatCompletionNonStream: vi.fn().mockRejectedValue(new Error("502")),
    };

    const result = await runAdvisorReview({
      llmApi,
      model: "reviewer-1",
      history,
    });

    expect(result.reason).toBe("unavailable");
    expect(result.text).toBe("");
  });

  it("fails open when the reviewer returns no message content", async () => {
    const llmApi: AdvisorLlmPort = {
      chatCompletionNonStream: vi.fn().mockResolvedValue({ choices: [] }),
    };

    const result = await runAdvisorReview({
      llmApi,
      model: "reviewer-1",
      history,
    });

    expect(result.reason).toBe("noUsableAnswer");
  });

  it("gives up on a slow reviewer after its own timeout", async () => {
    const llmApi: AdvisorLlmPort = {
      chatCompletionNonStream: vi.fn(
        (_request, signal) =>
          new Promise((_resolve, reject) => {
            signal.addEventListener("abort", () =>
              reject(new Error("aborted")),
            );
          }),
      ),
    };

    const started = Date.now();
    const result = await runAdvisorReview({
      llmApi,
      model: "reviewer-1",
      history,
      timeoutMs: 25,
    });

    expect(result.reason).toBe("unavailable");
    expect(Date.now() - started).toBeLessThan(2_000);
  });

  it("stops earlier when the run's own signal aborts", async () => {
    const controller = new AbortController();
    let seen: AbortSignal | undefined;
    const llmApi: AdvisorLlmPort = {
      chatCompletionNonStream: vi.fn((_request, signal) => {
        seen = signal;
        controller.abort();
        return Promise.reject(new Error("aborted"));
      }),
    };

    const result = await runAdvisorReview({
      llmApi,
      model: "reviewer-1",
      history,
      signal: controller.signal,
      timeoutMs: 60_000,
    });

    expect(seen?.aborted).toBe(true);
    expect(result.reason).toBe("unavailable");
  });

  it("does not call a model when there is none", async () => {
    const llmApi: AdvisorLlmPort = {
      chatCompletionNonStream: vi.fn(),
    };

    const result = await runAdvisorReview({
      llmApi,
      model: "",
      history,
    });

    expect(result.reason).toBe("noModel");
    expect(llmApi.chatCompletionNonStream).not.toHaveBeenCalled();
  });
});
