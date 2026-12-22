import * as fs from "fs/promises";
import * as http from "http";
import * as path from "path";

import {
  cleanupTestContext,
  createTestContext,
  runCLI,
} from "../test-utils/cli-helpers.js";
import {
  cleanupMockLLMServer,
  createMockLLMServer,
  type MockLLMServer,
} from "../test-utils/mock-llm-server.js";

/**
 * The Advisor end to end: the model calls the tool, the CLI asks the model
 * declared with the `advisor` role for a review, the review reaches the main
 * model in the next request, and the turn finishes on it. The mock server
 * tells the two kinds of call apart by the reviewer's system prompt, so the
 * run itself decides which model is the reviewer.
 */
const REVIEWER_PROMPT_MARKER = "You are the reviewer for a coding agent";
const REVIEW = {
  notes: [{ severity: "concern", note: "The Windows path was never run." }],
};

function sse(res: http.ServerResponse, chunks: unknown[]): void {
  res.writeHead(200, {
    "Content-Type": "text/event-stream",
    "Cache-Control": "no-cache",
    Connection: "keep-alive",
  });
  for (const chunk of chunks) {
    res.write(`data: ${JSON.stringify(chunk)}\n\n`);
  }
  res.write("data: [DONE]\n\n");
  res.end();
}

function readBody(req: http.IncomingMessage): Promise<any> {
  return new Promise((resolve) => {
    let body = "";
    req.on("data", (chunk) => (body += chunk.toString()));
    req.on("end", () => {
      try {
        resolve(body ? JSON.parse(body) : {});
      } catch {
        resolve({});
      }
    });
  });
}

function isReviewerRequest(body: any): boolean {
  const system = body?.messages?.[0]?.content;
  return typeof system === "string" && system.includes(REVIEWER_PROMPT_MARKER);
}

describe("E2E: the Advisor tool", () => {
  let context: Awaited<ReturnType<typeof createTestContext>>;
  let mockServer: MockLLMServer;
  const mainRequests: any[] = [];
  const reviewerRequests: any[] = [];

  beforeEach(async () => {
    mainRequests.length = 0;
    reviewerRequests.length = 0;
    context = await createTestContext();

    mockServer = await createMockLLMServer({
      customHandler: (req, res) => {
        void readBody(req).then((body) => {
          if (req.method !== "POST" || req.url !== "/chat/completions") {
            res.writeHead(404);
            res.end("Not found");
            return;
          }

          if (isReviewerRequest(body)) {
            reviewerRequests.push(body);
            res.writeHead(200, { "Content-Type": "application/json" });
            res.end(
              JSON.stringify({
                id: "review-1",
                object: "chat.completion",
                created: 0,
                model: body.model,
                choices: [
                  {
                    index: 0,
                    message: {
                      role: "assistant",
                      content: JSON.stringify(REVIEW),
                    },
                    finish_reason: "stop",
                  },
                ],
                usage: {
                  prompt_tokens: 10,
                  completion_tokens: 5,
                  total_tokens: 15,
                },
              }),
            );
            return;
          }

          if (body.stream !== true) {
            // The title call the run makes alongside the turn.
            res.writeHead(200, { "Content-Type": "application/json" });
            res.end(
              JSON.stringify({
                id: "title-1",
                object: "chat.completion",
                created: 0,
                model: body.model,
                choices: [
                  {
                    index: 0,
                    message: { role: "assistant", content: "Advisor review" },
                    finish_reason: "stop",
                  },
                ],
              }),
            );
            return;
          }

          mainRequests.push(body);
          if (mainRequests.length === 1) {
            sse(res, [
              {
                choices: [
                  {
                    index: 0,
                    delta: {
                      role: "assistant",
                      tool_calls: [
                        {
                          index: 0,
                          id: "call_advisor",
                          type: "function",
                          function: { name: "Advisor", arguments: "" },
                        },
                      ],
                    },
                  },
                ],
              },
              {
                choices: [
                  {
                    index: 0,
                    delta: {
                      tool_calls: [{ index: 0, function: { arguments: "{}" } }],
                    },
                  },
                ],
              },
              {
                choices: [{ index: 0, delta: {}, finish_reason: "tool_calls" }],
              },
            ]);
            return;
          }

          sse(res, [
            {
              choices: [
                {
                  index: 0,
                  delta: {
                    role: "assistant",
                    content: "Finished after the review.",
                  },
                },
              ],
            },
            {
              choices: [{ index: 0, delta: {}, finish_reason: "stop" }],
              usage: {
                prompt_tokens: 10,
                completion_tokens: 2,
                total_tokens: 12,
              },
            },
          ]);
        });
      },
    });

    const configPath = path.join(context.testDir, "advisor-config.yaml");
    await fs.writeFile(
      configPath,
      `name: Advisor
version: 0.0.1
schema: v1
models:
  - name: main
    provider: openai
    model: gpt-4
    contextLength: 128000
    apiKey: test-key
    apiBase: ${mockServer.url}
    roles:
      - chat
  - name: reviewer
    provider: openai
    model: reviewer-model
    contextLength: 128000
    apiKey: test-key
    apiBase: ${mockServer.url}
    roles:
      - advisor
`,
    );
    context.configPath = configPath;

    const onboardingFlagPath = path.join(
      context.testDir,
      ".tnt",
      ".onboarding_complete",
    );
    await fs.mkdir(path.dirname(onboardingFlagPath), { recursive: true });
    await fs.writeFile(onboardingFlagPath, new Date().toISOString());
  });

  afterEach(async () => {
    await cleanupMockLLMServer(mockServer);
    await cleanupTestContext(context);
  });

  it("asks the advisor-role model for a review and returns it to the main model", async () => {
    const result = await runCLI(context, {
      args: [
        "-p",
        "--config",
        context.configPath!,
        "Review your work before answering",
      ],
      timeout: 60_000,
    });

    expect(result.exitCode, result.stderr).toBe(0);
    expect(result.stdout).toContain("Finished after the review.");

    expect(reviewerRequests).toHaveLength(1);
    expect(reviewerRequests[0].model).toBe("reviewer-model");
    const reviewerPrompt = reviewerRequests[0].messages[1].content;
    expect(reviewerPrompt).toContain(
      "The task the agent is working on:\nReview your work before answering",
    );
    expect(reviewerPrompt).toContain("calls Advisor({})");

    expect(mainRequests.length).toBeGreaterThanOrEqual(2);
    const toolMessage = mainRequests[1].messages.find(
      (message: { role?: string }) => message.role === "tool",
    );
    expect(toolMessage?.content).toContain('<advisory severity="concern"');
    expect(toolMessage?.content).toContain("The Windows path was never run.");
    expect(result.stdout).not.toContain("did not return a usable review");
  }, 90_000);
});
