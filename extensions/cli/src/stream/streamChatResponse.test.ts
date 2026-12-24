import { ModelConfig } from "@tnt/config-yaml";
import { BaseLlmApi } from "@tnt/openai-adapters";
import type { ChatHistoryItem } from "core/index.js";
import { readFileTool } from "core/tools/readFile.js";
import { PreprocessedToolCall } from "core/tools/types.js";
import type { ChatCompletionChunk } from "openai/resources/chat/completions.mjs";
import { vi } from "vitest";

import { toolPermissionManager } from "core/permissions/permissionManager.js";
import { serviceContainer } from "core/services/ServiceContainer.js";
import { SERVICE_NAMES } from "core/services/types.js";
import { ToolCall } from "core/tools/executeToolCall.js";
import { searchCodeTool } from "core/tools/searchCode.js";
import { writeFileTool } from "core/tools/writeFile.js";

import {
  executeStreamedToolCalls,
  preprocessStreamedToolCalls,
} from "core/stream/streamChatResponse.helpers.js";
import { processStreamingResponse } from "core/stream/streamChatResponse.js";

// Test the chunk processing logic that was identified as buggy
describe("processStreamingResponse - content preservation", () => {
  // Mock dependencies
  let mockLlmApi: BaseLlmApi;
  let mockAbortController: AbortController;
  let mockModel: ModelConfig;
  let chunks: ChatCompletionChunk[];
  let chatHistory: ChatHistoryItem[];

  // Helper to create a content chunk
  function contentChunk(content: string): ChatCompletionChunk {
    return {
      id: "test",
      object: "chat.completion.chunk",
      created: Date.now(),
      model: "test-model",
      choices: [
        {
          index: 0,
          delta: { content },
          finish_reason: null,
        },
      ],
    };
  }

  // Helper to create a reasoning chunk, the separate channel providers use
  function reasoningChunk(reasoning: string): ChatCompletionChunk {
    return {
      id: "test",
      object: "chat.completion.chunk",
      created: Date.now(),
      model: "test-model",
      choices: [
        {
          index: 0,
          delta: { reasoning_content: reasoning } as any,
          finish_reason: null,
        },
      ],
    };
  }

  // Helper to create a tool call chunk
  function toolCallChunk(
    id: string,
    name?: string,
    args?: string,
  ): ChatCompletionChunk {
    return {
      id: "test",
      object: "chat.completion.chunk",
      created: Date.now(),
      model: "test-model",
      choices: [
        {
          index: 0,
          delta: {
            tool_calls: [
              {
                index: 0,
                id,
                type: "function",
                function: {
                  name: name || undefined,
                  arguments: args || undefined,
                },
              },
            ],
          },
          finish_reason: null,
        },
      ],
    };
  }

  // Helper to create a tool call chunk with optional ID
  function toolCallChunkWithIndex(
    index: number,
    id?: string,
    name?: string,
    args?: string,
  ): ChatCompletionChunk {
    const toolCall: any = {
      index,
      type: "function" as const,
      function: {},
    };

    if (id) toolCall.id = id;
    if (name) toolCall.function.name = name;
    if (args !== undefined) toolCall.function.arguments = args;

    return {
      id: "test",
      object: "chat.completion.chunk" as const,
      created: Date.now(),
      model: "test-model",
      choices: [
        {
          index: 0,
          delta: { tool_calls: [toolCall] },
          finish_reason: null,
        },
      ],
    };
  }

  beforeEach(() => {
    // Reset chunks for each test
    chunks = [];
    chatHistory = [
      {
        message: { role: "user", content: "Test prompt" },
        contextItems: [],
      },
    ];

    // Create a mock LLM API that returns our predefined chunks
    mockLlmApi = {
      chatCompletionStream: vi.fn().mockImplementation(async function* () {
        for (const chunk of chunks) {
          yield chunk;
        }
      }),
    } as unknown as BaseLlmApi;

    // Mock abort controller
    mockAbortController = {
      signal: { aborted: false },
    } as unknown as AbortController;

    // Mock model config
    mockModel = {
      model: "test-model",
      provider: "test-provider",
    } as unknown as ModelConfig;
  });

  it("keeps the reasoning channel separate from the answer", async () => {
    chunks = [
      reasoningChunk("checking the parser"),
      reasoningChunk(" and the call sites"),
      contentChunk("done"),
    ];

    const result = await processStreamingResponse({
      chatHistory,
      model: mockModel,
      llmApi: mockLlmApi,
      abortController: mockAbortController,
      systemMessage: "You are a helpful assistant.",
    });

    expect(result.content).toBe("done");
    expect(result.reasoning).toBe("checking the parser and the call sites");
  });

  it("content after tool calls is preserved", async () => {
    chunks = [
      contentChunk(""),
      toolCallChunk("call_123", "Read", '{"filepath": "/README.md"}'),
      contentChunk(""),
      contentChunk("I'll read the README file for you."),
    ];

    const result = await processStreamingResponse({
      chatHistory,
      model: mockModel,
      llmApi: mockLlmApi,
      abortController: mockAbortController,
      systemMessage: "You are a helpful assistant.",
    });

    expect(result.content).toBe("I'll read the README file for you.");
    expect(result.toolCalls.length).toBe(1);

    // Fixed: finalContent should preserve the content
    expect(result.finalContent).toBe("I'll read the README file for you.");
  });

  it("sends a dynamically reduced output token limit", async () => {
    mockModel = {
      ...mockModel,
      defaultCompletionOptions: { contextLength: 1000, maxTokens: 500 },
    } as ModelConfig;
    chatHistory = [
      {
        message: { role: "user", content: "x".repeat(3600) },
        contextItems: [],
      },
    ];
    chunks = [contentChunk("ok")];

    await processStreamingResponse({
      chatHistory,
      model: mockModel,
      llmApi: mockLlmApi,
      abortController: mockAbortController,
      systemMessage: "",
    });

    expect(mockLlmApi.chatCompletionStream).toHaveBeenCalledWith(
      expect.objectContaining({ max_tokens: 445 }),
      expect.anything(),
    );
  });

  it("content before tool calls is preserved", async () => {
    chunks = [
      contentChunk("Let me search for that. "),
      toolCallChunk("call_123", "search_code", '{"pattern": "test"}'),
    ];

    const result = await processStreamingResponse({
      chatHistory,
      model: mockModel,
      llmApi: mockLlmApi,
      abortController: mockAbortController,
      systemMessage: "You are a helpful assistant.",
    });

    expect(result.content).toBe("Let me search for that. ");
    expect(result.toolCalls.length).toBe(1);

    // Fixed: finalContent preserves content before tool calls
    expect(result.finalContent).toBe("Let me search for that. ");
  });

  it("handles the exact problematic sequence from the logs", async () => {
    chunks = [
      contentChunk(""),
      toolCallChunk("toolu_vrtx_01Jj9m9VbtwVZwcU6A311g6A", "Read", ""),
      toolCallChunk(
        "toolu_vrtx_01Jj9m9VbtwVZwcU6A311g6A",
        undefined,
        '{"filepath',
      ),
      toolCallChunk(
        "toolu_vrtx_01Jj9m9VbtwVZwcU6A311g6A",
        undefined,
        '": "/Use',
      ),
      toolCallChunk(
        "toolu_vrtx_01Jj9m9VbtwVZwcU6A311g6A",
        undefined,
        "rs/nate/gh/",
      ),
      toolCallChunk("toolu_vrtx_01Jj9m9VbtwVZwcU6A311g6A", undefined, "tnt"),
      toolCallChunk(
        "toolu_vrtx_01Jj9m9VbtwVZwcU6A311g6A",
        undefined,
        "/cli/README",
      ),
      toolCallChunk("toolu_vrtx_01Jj9m9VbtwVZwcU6A311g6A", undefined, '.md"}'),
      contentChunk(""),
      contentChunk("I'll read the README file for you."),
    ];

    const result = await processStreamingResponse({
      chatHistory,
      model: mockModel,
      llmApi: mockLlmApi,
      abortController: mockAbortController,
      systemMessage: "You are a helpful assistant.",
    });

    expect(result.content).toBe("I'll read the README file for you.");
    expect(result.toolCalls.length).toBe(1);

    // Fixed: content is preserved
    expect(result.finalContent).toBe("I'll read the README file for you.");

    // Verify the tool call was assembled correctly
    expect(result.toolCalls[0].name).toBe("Read");
    expect(result.toolCalls[0].argumentsStr).toBe(
      '{"filepath": "/Users/nate/gh/tnt/cli/README.md"}',
    );
  });

  it("shows content works fine without tool calls", async () => {
    chunks = [contentChunk("Hello "), contentChunk("world!")];

    const result = await processStreamingResponse({
      chatHistory,
      model: mockModel,
      llmApi: mockLlmApi,
      abortController: mockAbortController,
      systemMessage: "You are a helpful assistant.",
    });

    expect(result.content).toBe("Hello world!");
    expect(result.toolCalls.length).toBe(0);

    // Without tool calls, finalContent is correct
    expect(result.finalContent).toBe("Hello world!");
  });

  it("routes gpt-5 models through responsesStream and preserves streaming tool updates", async () => {
    const gpt5Chunks: ChatCompletionChunk[] = [
      {
        id: "resp_gpt5",
        object: "chat.completion.chunk",
        created: Date.now(),
        model: "gpt-5",
        choices: [
          {
            index: 0,
            delta: { role: "assistant" },
            finish_reason: null,
          },
        ],
      },
      {
        id: "resp_gpt5",
        object: "chat.completion.chunk",
        created: Date.now(),
        model: "gpt-5",
        choices: [
          {
            index: 0,
            delta: { content: "Analyzing repository…" },
            finish_reason: null,
          },
        ],
      },
      {
        id: "resp_gpt5",
        object: "chat.completion.chunk",
        created: Date.now(),
        model: "gpt-5",
        choices: [
          {
            index: 0,
            delta: {
              tool_calls: [
                {
                  index: 0,
                  id: "call_final",
                  type: "function",
                  function: {
                    name: "searchDocs",
                    arguments: '{"query":"unit',
                  },
                },
              ],
            },
            finish_reason: null,
          },
        ],
      },
      {
        id: "resp_gpt5",
        object: "chat.completion.chunk",
        created: Date.now(),
        model: "gpt-5",
        choices: [
          {
            index: 0,
            delta: {
              tool_calls: [
                {
                  index: 0,
                  type: "function",
                  function: {
                    arguments: ' tests"}',
                  },
                },
              ],
            },
            finish_reason: null,
          },
        ],
      },
      {
        id: "resp_gpt5",
        object: "chat.completion.chunk",
        created: Date.now(),
        model: "gpt-5",
        choices: [
          {
            index: 0,
            delta: {},
            finish_reason: "tool_calls",
          },
        ],
      },
    ];

    const responsesStream = vi.fn().mockImplementation(async function* () {
      for (const chunk of gpt5Chunks) {
        yield chunk;
      }
    });
    const chatCompletionStream = vi.fn().mockImplementation(async function* () {
      throw new Error("chatCompletionStream should not be used for gpt-5");
    });

    mockLlmApi = {
      responsesStream,
      chatCompletionStream,
    } as unknown as BaseLlmApi;

    mockModel = {
      model: "gpt-5-preview",
      provider: "openai",
    } as unknown as ModelConfig;

    const result = await processStreamingResponse({
      chatHistory,
      model: mockModel,
      llmApi: mockLlmApi,
      abortController: mockAbortController,
      systemMessage: "You are a helpful assistant.",
    });

    expect(responsesStream).toHaveBeenCalledTimes(1);
    expect(chatCompletionStream).not.toHaveBeenCalled();
    expect(result.content).toBe("Analyzing repository…");
    expect(result.toolCalls).toHaveLength(1);
    expect(result.toolCalls[0]).toMatchObject({
      id: "call_final",
      name: "searchDocs",
      arguments: { query: "unit tests" },
    });
    expect(result.shouldContinue).toBe(true);
  });

  it("handles provider that only sends tool ID in first chunk then uses index", async () => {
    chunks = [
      contentChunk("I'll read the README.md file for you and then say hello!"),
      // First chunk has ID
      toolCallChunkWithIndex(
        0,
        "toolu_vrtx_01ULx6UjdJ7B7bjf5WPHTXGz",
        "Read",
        "",
      ),
      // Subsequent chunks only have index, no ID
      toolCallChunkWithIndex(
        0,
        undefined,
        undefined,
        '{"filepath": "/Users/nate/gh/tnt/cli/README.md"}',
      ),
    ];

    const result = await processStreamingResponse({
      chatHistory,
      model: mockModel,
      llmApi: mockLlmApi,
      abortController: mockAbortController,
      systemMessage: "You are a helpful assistant.",
    });

    // Content is captured correctly
    expect(result.content).toBe(
      "I'll read the README.md file for you and then say hello!",
    );
    expect(result.toolCalls.length).toBe(1);

    // Fixed: finalContent preserves content
    expect(result.finalContent).toBe(
      "I'll read the README.md file for you and then say hello!",
    );

    // Tool call arguments are preserved using index mapping
    expect(result.toolCalls[0].name).toBe("Read");
    expect(result.toolCalls[0].argumentsStr).toBe(
      '{"filepath": "/Users/nate/gh/tnt/cli/README.md"}',
    );
  });

  it("handles realistic fragmented arguments from index-based provider", async () => {
    // Simulate the exact sequence from the user's logs with fragmented JSON
    chunks = [
      contentChunk("I'll read the README.md file for you and then say hello!"),
      // First chunk has ID
      toolCallChunkWithIndex(
        0,
        "toolu_vrtx_01ULx6UjdJ7B7bjf5WPHTXGz",
        "Read",
        "",
      ),
      // Subsequent chunks fragment the JSON arguments
      toolCallChunkWithIndex(0, undefined, undefined, '{"filepa'),
      toolCallChunkWithIndex(0, undefined, undefined, 'th"'),
      toolCallChunkWithIndex(0, undefined, undefined, ": "),
      toolCallChunkWithIndex(0, undefined, undefined, '"/U'),
      toolCallChunkWithIndex(0, undefined, undefined, "sers/nate/gh"),
      toolCallChunkWithIndex(0, undefined, undefined, "/tnt/cli"),
      toolCallChunkWithIndex(0, undefined, undefined, "/READ"),
      toolCallChunkWithIndex(0, undefined, undefined, "ME.m"),
      toolCallChunkWithIndex(0, undefined, undefined, 'd"}'),
    ];

    const result = await processStreamingResponse({
      chatHistory,
      model: mockModel,
      llmApi: mockLlmApi,
      abortController: mockAbortController,
      systemMessage: "You are a helpful assistant.",
    });

    // Fixed: Both issues are resolved
    // 1. Content is preserved
    expect(result.finalContent).toBe(
      "I'll read the README.md file for you and then say hello!",
    );

    // 2. Tool call arguments are assembled correctly
    expect(result.toolCalls[0].name).toBe("Read");
    expect(result.toolCalls[0].argumentsStr).toBe(
      '{"filepath": "/Users/nate/gh/tnt/cli/README.md"}',
    );
  });

  it("handles malformed chunk with empty choices array without crashing", async () => {
    // This reproduces the exact bug from the logs:
    // {"chunk":{"choices":[],"usage":{"completion_tokens":96,"prompt_tokens":711,"total_tokens":807,"prompt_tokens_details":{"cached_tokens":3353}},"created":1754927672408,"id":"","model":"claude-sonnet-4-20250514","object":"chat.completion.chunk"}}
    const malformedChunk: ChatCompletionChunk = {
      id: "",
      object: "chat.completion.chunk",
      created: 1754927672408,
      model: "claude-sonnet-4-20250514",
      choices: [], // Empty choices array - this causes the bug
      usage: {
        completion_tokens: 96,
        prompt_tokens: 711,
        total_tokens: 807,
        prompt_tokens_details: {
          cached_tokens: 3353,
        },
      },
    };

    chunks = [
      malformedChunk, // Put malformed chunk first to trigger the bug more clearly
      contentChunk("Hello "),
      contentChunk("world!"),
    ];

    // This should not throw an error: "Cannot read properties of undefined (reading 'delta')"
    let caughtError: any = null;
    try {
      await processStreamingResponse({
        chatHistory,
        model: mockModel,
        llmApi: mockLlmApi,
        abortController: mockAbortController,
        systemMessage: "You are a helpful assistant.",
      });
    } catch (error) {
      caughtError = error;
    }

    // Should NOT throw error about reading 'delta' property
    expect(caughtError).toBeNull();

    const result = await processStreamingResponse({
      chatHistory,
      model: mockModel,
      llmApi: mockLlmApi,
      abortController: mockAbortController,
      systemMessage: "You are a helpful assistant.",
    });

    expect(result.content).toBe("Hello world!");
    expect(result.toolCalls.length).toBe(0);
    expect(result.finalContent).toBe("Hello world!");
  });
});

// Tests for preprocessStreamedToolCalls function
describe("preprocessStreamedToolCalls", () => {
  beforeEach(() => {
    // The tool list is built through the service container, so a run that never
    // registered the model and the (empty) MCP connections failed every call at
    // lookup - which is why this block was skipped rather than fixed.
    serviceContainer.registerValue(SERVICE_NAMES.MODEL, {
      model: { name: "test-model" },
    } as never);
    serviceContainer.registerValue(SERVICE_NAMES.MCP, {
      connections: [],
      tools: [],
    } as never);
  });

  afterEach(() => {
    vi.restoreAllMocks();
  });

  it("preprocesses valid tool calls correctly", async () => {
    const toolCalls: ToolCall[] = [
      {
        id: "call_123",
        name: "Read",
        arguments: { filepath: "/path/to/file.txt" },
        argumentsStr: '{"filepath": "/path/to/file.txt"}',
        startNotified: false,
      },
    ];

    const callbacks = {
      onToolStart: vi.fn(),
      onToolError: vi.fn(),
    };

    const { preprocessedCalls, errorChatEntries } =
      await preprocessStreamedToolCalls(true, toolCalls, callbacks);

    // Should have one preprocessed call and no errors
    expect(preprocessedCalls).toHaveLength(1);
    expect(errorChatEntries).toHaveLength(0);
    expect(preprocessedCalls[0].name).toBe("Read");
    expect(preprocessedCalls[0].tool).toBeDefined();
    expect(preprocessedCalls[0].preprocessResult).toBeDefined();

    // Callbacks should not be called for successful preprocessing
    expect(callbacks.onToolStart).not.toHaveBeenCalled();
    expect(callbacks.onToolError).not.toHaveBeenCalled();
  });

  it("repairs a numeric string before validation rejects the call", async () => {
    const toolCalls: ToolCall[] = [
      {
        id: "call_repair",
        name: "Read",
        arguments: { filepath: "/tmp/tnt-repair-test.txt", start_line: "1" },
        argumentsStr:
          '{"filepath":"/tmp/tnt-repair-test.txt","start_line":"1"}',
        startNotified: false,
      },
    ];

    const { preprocessedCalls, errorChatEntries } =
      await preprocessStreamedToolCalls(true, toolCalls);

    expect(errorChatEntries).toHaveLength(0);
    expect(preprocessedCalls).toHaveLength(1);
    expect(preprocessedCalls[0].arguments.start_line).toBe(1);
    expect(preprocessedCalls[0].preprocessResult?.args.start_line).toBe(1);
  });

  it("repairs a known tool argument alias without spending a failed round", async () => {
    const toolCalls: ToolCall[] = [
      {
        id: "call_alias",
        name: "Read",
        arguments: { file_path: "src/a.ts" },
        argumentsStr: '{"file_path":"src/a.ts"}',
        startNotified: false,
      },
    ];

    const { preprocessedCalls, errorChatEntries } =
      await preprocessStreamedToolCalls(true, toolCalls);

    expect(errorChatEntries).toHaveLength(0);
    expect(preprocessedCalls).toHaveLength(1);
    expect(preprocessedCalls[0].arguments).toEqual({ filepath: "src/a.ts" });
  });

  it("accepts Claude Code's read range without a failed round", async () => {
    const toolCalls: ToolCall[] = [
      {
        id: "call_range",
        name: "Read",
        arguments: { file_path: "src/a.ts", offset: 9, limit: 20 },
        argumentsStr: '{"file_path":"src/a.ts","offset":9,"limit":20}',
        startNotified: false,
      },
    ];

    const { preprocessedCalls, errorChatEntries } =
      await preprocessStreamedToolCalls(true, toolCalls);

    expect(errorChatEntries).toHaveLength(0);
    // Read itself declares offset/limit, so the alias stays in the tool's own
    // spelling instead of being rewritten to a line range.
    expect(preprocessedCalls[0].arguments).toEqual({
      filepath: "src/a.ts",
      offset: 9,
      limit: 20,
    });
    expect(preprocessedCalls[0].preprocessResult?.args).toEqual({
      filepath: "src/a.ts",
      offset: 9,
      limit: 20,
    });
  });

  it("answers a bad call with what the tool wanted, not with a mock", async () => {
    const toolCalls: ToolCall[] = [
      {
        id: "call_456",
        name: "Read",
        arguments: { fliepath: "src/a.ts" },
        argumentsStr: '{"fliepath":"src/a.ts"}',
        startNotified: false,
      },
    ];

    const callbacks = {
      onToolStart: vi.fn(),
      onToolError: vi.fn(),
    };

    const { preprocessedCalls, errorChatEntries } =
      await preprocessStreamedToolCalls(true, toolCalls, callbacks);

    // Should have no preprocessed calls and one error
    expect(preprocessedCalls).toHaveLength(0);
    expect(errorChatEntries).toHaveLength(1);
    // The message the model reads has to be enough to fix the call in one round:
    // the argument that is missing, the one that arrived under another name, and
    // the shape to send.
    const content = String(errorChatEntries[0].content);
    expect(content).toContain('"filepath": required by this tool and not sent');
    expect(content).toContain('"filepath": string');
    expect(content).toContain('"filepath": string');

    // Callbacks should be called for errors
    expect(callbacks.onToolStart).toHaveBeenCalledWith(
      "Read",
      toolCalls[0].arguments,
      "call_456",
    );
    expect(callbacks.onToolError).toHaveBeenCalledWith(
      expect.stringContaining("Invalid arguments for tool"),
      "Read",
    );
  });

  it("handles tool not found errors", async () => {
    const toolCalls: ToolCall[] = [
      {
        id: "call_789",
        name: "nonexistent_tool",
        arguments: { some: "arg" },
        argumentsStr: '{"some": "arg"}',
        startNotified: false,
      },
    ];

    const { preprocessedCalls, errorChatEntries } =
      await preprocessStreamedToolCalls(true, toolCalls);

    // Should have no preprocessed calls and one error
    expect(preprocessedCalls).toHaveLength(0);
    expect(errorChatEntries).toHaveLength(1);
    expect(errorChatEntries[0].content).toContain(
      "Tool nonexistent_tool not found",
    );
  });
});

// Tests for executeStreamedToolCalls function
describe("executeStreamedToolCalls", () => {
  beforeEach(() => {
    // The policy is read from the service container when the caller does not
    // pass one, and the container has no factory here - which is what the block
    // used to fail on.
    serviceContainer.registerValue(SERVICE_NAMES.TOOL_PERMISSIONS, {
      permissions: { policies: [{ tool: "*", permission: "allow" }] },
    } as never);
    // Reset spies
    vi.spyOn(toolPermissionManager, "requestPermission").mockReset();
    vi.spyOn(toolPermissionManager, "on").mockReset();
    vi.spyOn(toolPermissionManager, "off").mockReset();
  });

  it("executes tool calls with allowed permissions", async () => {
    // Setup spies instead of mocks
    const permissionsModule =
      await import("core/permissions/toolPermissionChecker.js");
    vi.spyOn(permissionsModule, "checkToolPermission").mockReturnValue({
      permission: "allow",
    });

    const toolsModule = await import("core/tools/executeToolCall.js");
    const mockedExecuteToolCall = vi
      .spyOn(toolsModule, "executeToolCall")
      .mockResolvedValue("Tool execution successful");

    // Create preprocessed tool call
    const preprocessedCalls: PreprocessedToolCall[] = [
      {
        id: "call_123",
        name: "Read",
        arguments: { filepath: "/test.txt" },
        argumentsStr: '{"filepath": "/test.txt"}',
        startNotified: false,
        tool: readFileTool,
      },
    ];

    const callbacks = {
      onToolStart: vi.fn(),
      onToolResult: vi.fn(),
      onToolError: vi.fn(),
    };

    const { chatHistoryEntries } = await executeStreamedToolCalls(
      preprocessedCalls,
      callbacks,
    );

    // Verify results
    expect(chatHistoryEntries).toHaveLength(1);
    expect(chatHistoryEntries[0].content).toBe("Tool execution successful");
    expect(callbacks.onToolStart).toHaveBeenCalledWith(
      "Read",
      {
        filepath: "/test.txt",
      },
      "call_123",
    );
    expect(callbacks.onToolResult).toHaveBeenCalledWith(
      "Tool execution successful",
      "Read",
      "done",
      "call_123",
      {
        filepath: "/test.txt",
      },
    );
    // The executor is handed the call it should run - the id and name are the
    // parts this asserts, because the message it runs with may have been
    // rewritten by a hook or the tool's own preprocess.
    expect(mockedExecuteToolCall).toHaveBeenCalledTimes(1);
    expect(mockedExecuteToolCall.mock.calls[0][0]).toEqual(
      expect.objectContaining({ id: "call_123", name: "Read" }),
    );
  });

  it("handles permission denied correctly", async () => {
    // Setup permission to ask
    const permissionsModule =
      await import("core/permissions/toolPermissionChecker.js");
    vi.spyOn(permissionsModule, "checkToolPermission").mockReturnValue({
      permission: "ask",
    });

    // Spy on permission request to be denied
    vi.spyOn(toolPermissionManager, "requestPermission").mockResolvedValue({
      approved: false,
    });

    // Add event listener mock
    vi.spyOn(toolPermissionManager, "on").mockImplementation(
      (event: any, callback: any) => {
        if (event === "permissionRequested") {
          // Immediately trigger the callback to simulate event
          callback({
            requestId: "req_123",
            toolCall: {
              name: "Write",
              arguments: {
                filepath: "/test.txt",
                content: "data",
              },
            },
          });
        }
        return toolPermissionManager;
      },
    );

    // Create preprocessed tool call
    const preprocessedCalls: PreprocessedToolCall[] = [
      {
        id: "call_456",
        name: "Write",
        arguments: { filepath: "/test.txt", content: "data" },
        argumentsStr: '{"filepath": "/test.txt", "content": "data"}',
        startNotified: false,
        tool: writeFileTool,
      },
      {
        id: "call_457",
        name: "Write",
        arguments: { filepath: "/test.txt", content: "data" },
        argumentsStr: '{"filepath": "/test.txt", "content": "data"}',
        startNotified: false,
        tool: writeFileTool,
      },
    ];

    const callbacks = {
      onToolStart: vi.fn(),
      onToolResult: vi.fn(),
      onToolPermissionRequest: vi.fn(),
    };

    const { chatHistoryEntries, hasRejection } = await executeStreamedToolCalls(
      preprocessedCalls,
      callbacks,
    );

    // Verify results
    expect(hasRejection).toEqual(true);
    expect(chatHistoryEntries).toHaveLength(2);
    expect(chatHistoryEntries[0].content).toBe("Permission denied by user");
    // Each call of the turn is answered on its own: a rejection marks the turn
    // through `hasRejection`, it does not silently rewrite the next call's
    // answer into "cancelled".
    expect(chatHistoryEntries[1].content).toBe("Permission denied by user");
    expect(callbacks.onToolStart).toHaveBeenCalledWith(
      "Write",
      {
        filepath: "/test.txt",
        content: "data",
      },
      "call_456",
    );
    expect(callbacks.onToolResult).toHaveBeenCalledWith(
      "Permission denied by user",
      "Write",
      "canceled",
      "call_456",
    );
    expect(callbacks.onToolPermissionRequest).toHaveBeenCalledWith(
      "Write",
      { filepath: "/test.txt", content: "data" },
      "req_123",
      undefined,
      { toolCallId: "call_456" },
    );
  });

  it("handles tool execution errors", async () => {
    // Setup spies
    const permissionsModule =
      await import("core/permissions/toolPermissionChecker.js");
    vi.spyOn(permissionsModule, "checkToolPermission").mockReturnValue({
      permission: "allow",
    });

    const toolsModule = await import("core/tools/executeToolCall.js");
    vi.spyOn(toolsModule, "executeToolCall").mockRejectedValue(
      new Error("Execution failed"),
    );

    // Create preprocessed tool call
    const preprocessedCalls: PreprocessedToolCall[] = [
      {
        id: "call_789",
        name: "search_code",
        arguments: { pattern: "test" },
        argumentsStr: '{"pattern": "test"}',
        startNotified: false,
        tool: searchCodeTool,
      },
    ];

    const callbacks = {
      onToolStart: vi.fn(),
      onToolError: vi.fn(),
    };

    const { chatHistoryEntries, hasRejection } = await executeStreamedToolCalls(
      preprocessedCalls,
      callbacks,
    );

    // Verify results
    expect(chatHistoryEntries).toHaveLength(1);
    expect(chatHistoryEntries[0].content).toContain(
      "Error executing tool search_code",
    );
    expect(chatHistoryEntries[0].content).toContain("Execution failed");
    expect(callbacks.onToolStart).toHaveBeenCalledWith(
      "search_code",
      {
        pattern: "test",
      },
      "call_789",
    );
    expect(callbacks.onToolError).toHaveBeenCalledWith(
      expect.stringContaining(
        "Error executing tool search_code: Execution failed",
      ),
      "search_code",
    );
  });
});
