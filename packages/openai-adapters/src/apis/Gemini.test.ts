import { describe, expect, it } from "vitest";

import { GeminiApi, splitGeminiApiBase } from "./Gemini.js";

describe("splitGeminiApiBase", () => {
  // The SDK composes <baseUrl>/<apiVersion>/..., so these two must be split
  // out of the single apiBase TNT stores. Getting this wrong either sends
  // custom endpoints to Google or duplicates the version in the path.
  it("splits the official endpoint", () => {
    expect(
      splitGeminiApiBase("https://generativelanguage.googleapis.com/v1beta/"),
    ).toEqual({
      baseUrl: "https://generativelanguage.googleapis.com",
      apiVersion: "v1beta",
    });
  });

  it("splits a local gateway endpoint", () => {
    expect(splitGeminiApiBase("http://127.0.0.1:3425/v1beta/")).toEqual({
      baseUrl: "http://127.0.0.1:3425",
      apiVersion: "v1beta",
    });
  });

  it("keeps a path prefix a gateway proxies under", () => {
    expect(splitGeminiApiBase("https://gw.example.com/proxy/v1beta/")).toEqual({
      baseUrl: "https://gw.example.com/proxy",
      apiVersion: "v1beta",
    });
  });

  it("recognises the stable version segment", () => {
    expect(
      splitGeminiApiBase("https://generativelanguage.googleapis.com/v1/"),
    ).toEqual({
      baseUrl: "https://generativelanguage.googleapis.com",
      apiVersion: "v1",
    });
  });

  it("falls back to the origin when there is no version segment", () => {
    expect(splitGeminiApiBase("http://localhost:11434/")).toEqual({
      baseUrl: "http://localhost:11434",
    });
  });
});

describe("GeminiApi", () => {
  const api = new GeminiApi({
    provider: "gemini",
    apiKey: "test-key",
  });

  describe("_convertBody merges consecutive same-role messages", () => {
    it("merges consecutive tool responses into a single user turn", () => {
      const result = api._convertBody(
        {
          model: "gemini-2.5-flash",
          messages: [
            { role: "user", content: "Use the tools" },
            {
              role: "assistant",
              content: null,
              tool_calls: [
                {
                  id: "call_1",
                  type: "function" as const,
                  function: { name: "tool_a", arguments: "{}" },
                },
                {
                  id: "call_2",
                  type: "function" as const,
                  function: { name: "tool_b", arguments: "{}" },
                },
              ],
            },
            {
              role: "tool" as const,
              content: "result_a",
              tool_call_id: "call_1",
            },
            {
              role: "tool" as const,
              content: "result_b",
              tool_call_id: "call_2",
            },
          ],
        },
        true,
      );

      // Should be: user, model(functionCalls), user(functionResponses merged)
      expect(result.contents).toHaveLength(3);
      expect(result.contents[0].role).toBe("user");
      expect(result.contents[1].role).toBe("model");
      expect(result.contents[2].role).toBe("user");
      // Both function responses merged into one user turn
      expect(result.contents[2].parts).toHaveLength(2);
      expect(result.contents[2].parts[0]).toHaveProperty("functionResponse");
      expect(result.contents[2].parts[1]).toHaveProperty("functionResponse");
    });

    it("merges tool responses with following user message", () => {
      const result = api._convertBody(
        {
          model: "gemini-2.5-flash",
          messages: [
            { role: "user", content: "Use the tool" },
            {
              role: "assistant",
              content: null,
              tool_calls: [
                {
                  id: "call_1",
                  type: "function" as const,
                  function: { name: "tool_a", arguments: "{}" },
                },
              ],
            },
            {
              role: "tool" as const,
              content: "result_a",
              tool_call_id: "call_1",
            },
            { role: "user", content: "Now do something else" },
          ],
        },
        true,
      );

      // tool response (user) + user message should merge
      expect(result.contents).toHaveLength(3);
      expect(result.contents[2].role).toBe("user");
      expect(result.contents[2].parts).toHaveLength(2);
    });

    it("merges consecutive model messages", () => {
      const result = api._convertBody(
        {
          model: "gemini-2.5-flash",
          messages: [
            { role: "user", content: "Hello" },
            { role: "assistant", content: "First response" },
            { role: "assistant", content: "Second response" },
          ],
        },
        true,
      );

      // Two assistant messages should merge into one model message
      expect(result.contents).toHaveLength(2);
      expect(result.contents[1].role).toBe("model");
      expect(result.contents[1].parts).toHaveLength(2);
    });

    it("preserves already-alternating messages unchanged", () => {
      const result = api._convertBody(
        {
          model: "gemini-2.5-flash",
          messages: [
            { role: "user", content: "Hello" },
            { role: "assistant", content: "Hi there" },
            { role: "user", content: "How are you?" },
          ],
        },
        true,
      );

      expect(result.contents).toHaveLength(3);
      expect(result.contents[0].role).toBe("user");
      expect(result.contents[1].role).toBe("model");
      expect(result.contents[2].role).toBe("user");
    });
  });
});

import { createServer, type Server } from "node:http";
import { afterAll, beforeAll } from "vitest";
import { geminiThinkingConfig } from "./Gemini.js";

describe("thinking config is model-generation aware", () => {
  it("uses a level for 3.x and a budget for 2.5", () => {
    expect(geminiThinkingConfig("gemini-3-flash-preview", "high")).toEqual({
      thinkingLevel: "HIGH",
      includeThoughts: true,
    });
    expect(geminiThinkingConfig("gemini-2.5-flash", "high")).toEqual({
      thinkingBudget: 16384,
      includeThoughts: true,
    });
    expect(geminiThinkingConfig("gemini-2.5-flash", undefined)).toBeUndefined();
  });
});

describe("_convertBody completeness", () => {
  const api = new GeminiApi({ provider: "gemini", apiKey: "test-key" });

  it("maps tool_choice, response_format and generation fields", () => {
    const result: any = api._convertBody(
      {
        model: "gemini-2.5-flash",
        messages: [
          { role: "system", content: "first" },
          { role: "developer", content: "second" } as any,
          { role: "user", content: "hi" },
        ],
        tools: [
          {
            type: "function",
            function: {
              name: "lookup",
              parameters: {
                type: "object",
                properties: {
                  q: { anyOf: [{ type: "string" }, { type: "null" }] },
                  n: { type: ["integer", "null"] },
                },
              },
            },
          } as any,
        ],
        tool_choice: { type: "function", function: { name: "lookup" } },
        response_format: {
          type: "json_schema",
          json_schema: { name: "out", schema: { type: "object" } },
        },
        max_completion_tokens: 123,
        presence_penalty: 0.5,
        seed: 7,
        reasoning_effort: "low",
      } as any,
      true,
    );
    expect(result.systemInstruction.parts[0].text).toBe("first\n\nsecond");
    expect(result.toolConfig.functionCallingConfig).toEqual({
      mode: "ANY",
      allowedFunctionNames: ["lookup"],
    });
    expect(result.generationConfig.responseMimeType).toBe("application/json");
    expect(result.generationConfig.responseJsonSchema).toEqual({
      type: "object",
    });
    expect(result.generationConfig.maxOutputTokens).toBe(123);
    expect(result.generationConfig.presencePenalty).toBe(0.5);
    expect(result.generationConfig.seed).toBe(7);
    expect(result.generationConfig.thinkingConfig.thinkingBudget).toBe(2048);
    const props =
      result.tools[0].functionDeclarations[0].parameters.properties;
    expect(props.q).toMatchObject({ type: "STRING", nullable: true });
    expect(props.n).toMatchObject({ type: "INTEGER", nullable: true });
  });

  it("keeps attachment mime types and assistant text with tool calls", () => {
    const result: any = api._convertBody(
      {
        model: "gemini-2.5-flash",
        messages: [
          {
            role: "user",
            content: [
              { type: "text", text: "look" },
              {
                type: "image_url",
                image_url: { url: "data:image/png;base64,AAAA" },
              },
              {
                type: "input_audio",
                input_audio: { data: "BBBB", format: "mp3" },
              },
            ],
          } as any,
          {
            role: "assistant",
            content: "calling",
            tool_calls: [
              {
                id: "c1",
                type: "function",
                function: { name: "lookup", arguments: "{}" },
              },
            ],
          } as any,
        ],
      },
      true,
    );
    expect(result.contents[0].parts[1].inlineData.mimeType).toBe("image/png");
    expect(result.contents[0].parts[2].inlineData.mimeType).toBe("audio/mpeg");
    expect(result.contents[1].parts[0]).toEqual({ text: "calling" });
    expect(result.contents[1].parts[1]).toHaveProperty("functionCall");
  });
});

// A local mock of the native endpoint: verifies the SDK request path and
// body shape, and that thought parts, parallel calls, finish reason and
// cached/thinking usage survive the stream conversion. This is not a live
// API check.
describe("mock native endpoint", () => {
  let server: Server;
  let base: string;
  let lastBody: any;
  let lastUrl = "";

  beforeAll(async () => {
    server = createServer((req, res) => {
      lastUrl = req.url ?? "";
      let raw = "";
      req.on("data", (c) => (raw += c));
      req.on("end", () => {
        lastBody = raw ? JSON.parse(raw) : undefined;
        if (lastUrl.includes(":streamGenerateContent")) {
          res.writeHead(200, { "Content-Type": "text/event-stream" });
          const chunk = (obj: any) =>
            res.write(`data: ${JSON.stringify(obj)}\r\n\r\n`);
          chunk({
            candidates: [
              {
                content: {
                  role: "model",
                  parts: [{ text: "thinking aloud", thought: true }],
                },
              },
            ],
          });
          chunk({
            candidates: [
              {
                content: {
                  role: "model",
                  parts: [
                    { functionCall: { name: "a", args: { x: 1 } } },
                    { functionCall: { name: "b", args: { y: 2 } } },
                  ],
                },
                finishReason: "STOP",
              },
            ],
            usageMetadata: {
              promptTokenCount: 100,
              cachedContentTokenCount: 40,
              candidatesTokenCount: 10,
              thoughtsTokenCount: 5,
              totalTokenCount: 115,
            },
          });
          res.end();
        } else if (lastUrl.includes(":batchEmbedContents")) {
          res.writeHead(200, { "Content-Type": "application/json" });
          res.end(JSON.stringify({ embeddings: [{ values: [0.1, 0.2] }] }));
        } else if (lastUrl.endsWith("/models")) {
          res.writeHead(200, { "Content-Type": "application/json" });
          res.end(
            JSON.stringify({ models: [{ name: "models/gemini-2.5-flash" }] }),
          );
        } else {
          res.writeHead(404).end("{}");
        }
      });
    });
    await new Promise<void>((resolve) => server.listen(0, "127.0.0.1", resolve));
    const address = server.address() as any;
    base = `http://127.0.0.1:${address.port}/v1beta/`;
  });

  afterAll(() => server.close());

  it("streams thought, parallel calls, finish and usage", async () => {
    const api = new GeminiApi({
      provider: "gemini",
      apiKey: "test-key",
      apiBase: base,
    });
    const chunks: any[] = [];
    for await (const chunk of api.chatCompletionStream(
      {
        model: "gemini-2.5-flash",
        messages: [{ role: "user", content: "hi" }],
        reasoning_effort: "medium",
        stream: true,
      } as any,
      new AbortController().signal,
    )) {
      chunks.push(chunk);
    }
    expect(lastUrl).toContain(
      "/v1beta/models/gemini-2.5-flash:streamGenerateContent",
    );
    expect(lastBody.generationConfig.thinkingConfig).toEqual({
      thinkingBudget: 8192,
      includeThoughts: true,
    });
    const reasoning = chunks
      .map((c) => c.choices[0]?.delta?.reasoning_content)
      .filter(Boolean);
    expect(reasoning).toEqual(["thinking aloud"]);
    const calls = chunks.flatMap(
      (c) => c.choices[0]?.delta?.tool_calls ?? [],
    );
    expect(calls.map((c: any) => c.index)).toEqual([0, 1]);
    expect(calls.map((c: any) => c.function.name)).toEqual(["a", "b"]);
    const finishes = chunks.map((c) => c.choices[0]?.finish_reason);
    expect(finishes).toContain("tool_calls");
    const usage = chunks.find((c) => c.usage)?.usage;
    expect(usage.prompt_tokens).toBe(100);
    expect(usage.prompt_tokens_details.cached_tokens).toBe(40);
    expect(usage.completion_tokens_details.reasoning_tokens).toBe(5);
  });

  it("embeds and lists models against the native shapes", async () => {
    const api = new GeminiApi({
      provider: "gemini",
      apiKey: "test-key",
      apiBase: base,
    });
    const embedded = await api.embed({
      model: "gemini-embedding-001",
      input: "hello",
    } as any);
    expect(lastUrl).toContain(
      "/v1beta/models/gemini-embedding-001:batchEmbedContents",
    );
    expect(embedded.data[0].embedding).toEqual([0.1, 0.2]);
    const models = await api.list();
    expect(models.map((m) => m.id)).toEqual(["gemini-2.5-flash"]);
  });
});
