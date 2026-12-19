import { ChatHistoryItem, ChatMessage, IDE, PromptLog, Session } from "core";
import {
  FromWebviewProtocol,
  ToCoreProtocol,
  ToWebviewProtocol,
} from "core/protocol";
import { Message } from "core/protocol/messenger";
import { MessageIde } from "core/protocol/messenger/messageIde";
import {
  GeneratorReturnType,
  GeneratorYieldType,
  WebviewSingleProtocolMessage,
} from "core/protocol/util";
import type {
  AcpConfigOption,
  AcpKernelInfo,
} from "../components/modelSelection/acpTypes";
import { IIdeMessenger } from "./IdeMessenger";

type MockResponses = Partial<{
  [K in keyof FromWebviewProtocol]: FromWebviewProtocol[K][1];
}>;

export type MockResponseHandler<T extends keyof FromWebviewProtocol> = (
  input: FromWebviewProtocol[T][0],
) => Promise<FromWebviewProtocol[T][1]>;

type MockResponseHandlers = Partial<{
  [K in keyof FromWebviewProtocol]: MockResponseHandler<K>;
}>;

const DEFAULT_MOCK_CORE_RESPONSES: MockResponses = {
  fileExists: true,
  getCurrentFile: {
    isUntitled: false,
    contents: "Current file contents",
    path: "file:///Users/user/workspace1/current_file.py",
  },
  getWorkspaceDirs: [
    "file:///Users/user/workspace1",
    "file:///Users/user/workspace2",
  ],
  "history/list": [],
  "docs/getIndexedPages": [],
  "history/save": undefined,
  "config/getSerializedProfileInfo": {
    profileId: "local",
    profiles: [],
    result: {
      config: {
        tools: [],
        slashCommands: [],
        contextProviders: [],
        mcpServerStatuses: [],
        modelsByRole: {
          chat: [],
          apply: [],
          edit: [],
          summarize: [],
          autocomplete: [],
          rerank: [],
          embed: [],
          subagent: [],
          search: [],
        },
        selectedModelByRole: {
          chat: null,
          apply: null,
          edit: null,
          summarize: null,
          autocomplete: null,
          rerank: null,
          embed: null,
          subagent: null,
          search: null,
        },
        rules: [],
      },
      errors: [],
      configLoadInterrupted: false,
    },
  },
  "chatDescriber/describe": "Session summary",
  applyToFile: undefined,
  acceptDiff: undefined,
  readFile: "File contents",
  "tools/call": {
    contextItems: [
      {
        content: "Tool call executed successfully",
        name: "Tool Result",
        description: "Mock tool result",
      },
    ],
  },
  "context/getSymbolsForFiles": {},
  "tools/preprocessArgs": {
    preprocessedArgs: undefined,
  },
  "llm/compileChat": {
    compiledChatMessages: [],
    didPrune: false,
    contextPercentage: 0.5,
  },
  "context/getContextItems": [
    {
      id: {
        providerTitle: "mock",
        itemId: "mock",
      },
      content: "Mock current file content",
      name: "Mock File",
      description: "Mock file for testing",
      uri: {
        type: "file",
        value: "file:///Users/test/mock-file.ts",
      },
    },
  ],
};

const DEFAULT_MOCK_CORE_RESPONSE_HANDLERS: MockResponseHandlers = {
  "permissions/setMode": async () => undefined,
  "agent/runTurn": async ({ history }) => ({
    turnId: "mock-turn",
    history,
  }),
  "agent/interruptTurn": async () => undefined,
  "agent/permissionResponse": async () => undefined,
  "tools/evaluatePolicy": async (data) => {
    return {
      policy: data.basePolicy,
      displayValue: undefined,
    };
  },
};

// ACP shell mock: native TNT plus one external example kernel, so the
// three-level selector and kernel management work in preview/tests.
export const MOCK_ACP_KERNELS: AcpKernelInfo[] = [
  {
    id: "tnt",
    name: "TNT",
    kind: "native",
    enabled: true,
    installed: true,
    builtin: true,
  },
  {
    id: "claude-code",
    name: "Claude Code",
    kind: "external",
    command: "claude-agent-acp",
    enabled: true,
    installed: true,
    builtin: true,
  },
  {
    id: "codex",
    name: "Codex",
    kind: "external",
    command: "codex-acp",
    enabled: true,
    installed: false,
    installHint: "Install the Codex ACP adapter to enable this kernel.",
    builtin: true,
  },
];

export function mockAcpConfigOptions(): AcpConfigOption[] {
  return [
    {
      type: "select",
      id: "model",
      name: "Model",
      category: "model",
      currentValue: "sonnet",
      options: [
        {
          group: "claude",
          name: "Claude",
          options: [
            { value: "opus", name: "Opus", description: "Most capable" },
            { value: "sonnet", name: "Sonnet" },
          ],
        },
        { value: "haiku", name: "Haiku", description: "Fastest" },
      ],
    },
    {
      type: "select",
      id: "mode",
      name: "Mode",
      category: "mode",
      currentValue: "default",
      options: [
        { value: "default", name: "Default" },
        { value: "plan", name: "Plan" },
        { value: "acceptEdits", name: "Accept edits" },
      ],
    },
    {
      type: "select",
      id: "context",
      name: "Context",
      category: "model_config",
      currentValue: "200K",
      options: [
        { value: "200K", name: "200K" },
        { value: "1M", name: "1M" },
      ],
    },
    {
      type: "select",
      id: "effort",
      name: "Effort",
      category: "thought_level",
      currentValue: "high",
      options: [
        { value: "low", name: "Low" },
        { value: "high", name: "High" },
        { value: "max", name: "Max" },
      ],
    },
    {
      type: "boolean",
      id: "fast",
      name: "Fast",
      category: "speed",
      currentValue: false,
    },
  ];
}

const DEFAULT_CHAT_RESPONSE: ChatMessage[] = [
  {
    role: "assistant",
    content: "This is a test",
  },
];
export class MockIdeMessenger implements IIdeMessenger {
  ide: IDE;

  private sessions = new Map<string, Session>();
  private messageSeq = 0;
  private acpKernels: AcpKernelInfo[] = structuredClone(MOCK_ACP_KERNELS);
  private acpConfigOptions: AcpConfigOption[] = mockAcpConfigOptions();
  private acpModes = {
    currentModeId: "default",
    availableModes: [
      { id: "default", name: "Default" },
      { id: "plan", name: "Plan" },
    ],
  };

  constructor() {
    this.ide = new MessageIde(
      async (messageType, data) => {
        const response = await this.request.bind(this)(messageType, data);
        if (response.status === "error") {
          throw new Error(response.error);
        } else {
          return response.content;
        }
      },
      (messageType, callback) => {
        return;
      },
    );
  }

  private toHistoryItem(message: ChatMessage): ChatHistoryItem {
    const messageWithId = {
      ...message,
      id:
        (message as { id?: string }).id ?? `mock-message-${++this.messageSeq}`,
    } as unknown as ChatMessage;
    const item: ChatHistoryItem = {
      message: messageWithId,
      contextItems: [],
    };
    const toolCalls = "toolCalls" in message ? message.toolCalls : undefined;
    if (toolCalls?.length) {
      item.toolCallStates = toolCalls.map((toolCall) => {
        const toolCallId = toolCall.id ?? `mock-tool-${++this.messageSeq}`;
        let parsedArgs: unknown = {};
        try {
          parsedArgs = JSON.parse(toolCall.function?.arguments || "{}");
        } catch {
          parsedArgs = {};
        }
        return {
          toolCallId,
          toolCall: {
            id: toolCallId,
            type: "function" as const,
            function: {
              name: toolCall.function?.name ?? "",
              arguments: toolCall.function?.arguments ?? "",
            },
          },
          status: "generated" as const,
          parsedArgs,
        };
      });
    }
    return item;
  }

  /**
   * Mirrors the host contract: the engine owns the turn, persists the session,
   * and the webview reads it back after the turn settles.
   */
  private completeMockTurn(
    sessionId: string,
    history: ChatHistoryItem[],
  ): { turnId: string; history: ChatHistoryItem[] } {
    const turnHistory = [
      ...history,
      ...this.chatResponse.map((message) => this.toHistoryItem(message)),
    ];
    this.sessions.set(sessionId, {
      sessionId,
      title: "Mock session",
      workspaceDirectory: "",
      history: turnHistory,
    });
    return { turnId: "mock-turn", history: turnHistory };
  }

  private loadMockSession(id: string): Session {
    return (
      this.sessions.get(id) ?? {
        sessionId: id,
        title: "Mock session",
        workspaceDirectory: "",
        history: [],
      }
    );
  }

  private engineHandlers(): MockResponseHandlers {
    return {
      ...DEFAULT_MOCK_CORE_RESPONSE_HANDLERS,
      "agent/runTurn": async ({ sessionId, history }) =>
        this.completeMockTurn(sessionId, history),
      "history/load": async ({ id }) => this.loadMockSession(id),
      // ACP shell handlers.
      "acp/listKernels": async () => ({
        kernels: structuredClone(this.acpKernels),
      }),
      "acp/openSession": async ({ kernelId }: { kernelId: string }) => {
        const kernel = this.acpKernels.find((k) => k.id === kernelId);
        if (!kernel) {
          throw new Error(`Unknown kernel: ${kernelId}`);
        }
        if (!kernel.installed) {
          throw new Error(
            kernel.installHint ?? `${kernel.name} is not installed`,
          );
        }
        if (!kernel.enabled) {
          throw new Error(`${kernel.name} is disabled`);
        }
        this.acpConfigOptions = mockAcpConfigOptions();
        return {
          kernelId,
          configOptions: structuredClone(this.acpConfigOptions),
          modes: structuredClone(this.acpModes),
          agentName: kernel.name,
        };
      },
      "acp/setConfigOption": async ({
        configId,
        value,
      }: {
        configId: string;
        value: string | boolean;
      }) => {
        this.acpConfigOptions = this.acpConfigOptions.map((option) =>
          option.id === configId
            ? ({ ...option, currentValue: value } as AcpConfigOption)
            : option,
        );
        return { configOptions: structuredClone(this.acpConfigOptions) };
      },
      "acp/setMode": async ({ modeId }: { modeId: string }) => {
        this.acpModes = { ...this.acpModes, currentModeId: modeId };
        return { modes: structuredClone(this.acpModes) };
      },
      "acp/closeSession": async () => undefined,
      "acp/manageKernel": async (input: {
        action: "add" | "remove" | "setEnabled";
        kernel?: { id: string; name: string; command: string; args?: string[] };
        kernelId?: string;
        enabled?: boolean;
      }) => {
        if (input.action === "add" && input.kernel) {
          const id =
            input.kernel.id ??
            input.kernel.name.toLowerCase().replace(/[^a-z0-9]+/g, "-");
          this.acpKernels = [
            ...this.acpKernels.filter((k) => k.id !== id),
            {
              id,
              name: input.kernel.name,
              kind: "external",
              command: input.kernel.command,
              args: input.kernel.args,
              enabled: true,
              installed: true,
              builtin: false,
            },
          ];
        } else if (input.action === "remove") {
          this.acpKernels = this.acpKernels.filter(
            (k) => k.id !== input.kernelId || k.builtin,
          );
        } else if (input.action === "setEnabled") {
          this.acpKernels = this.acpKernels.map((k) =>
            k.id === input.kernelId ? { ...k, enabled: !!input.enabled } : k,
          );
        }
        return { kernels: structuredClone(this.acpKernels) };
      },
    };
  }

  /**
   * Simulates a message being sent from the IDE to the webview
   * @param messageType The type of message to send
   * @param data The data to send with the message
   */
  mockMessageToWebview<T extends keyof ToWebviewProtocol>(
    messageType: T,
    data: ToWebviewProtocol[T][0],
  ): void {
    // Create a message object that matches what the useWebviewListener hook expects
    const messageData: Message<ToWebviewProtocol[T][0]> = {
      messageType,
      data,
      messageId: `mock-${Date.now()}-${Math.random().toString(36).substring(2)}`,
    };

    // Dispatch a custom message event that the window event listener will pick up
    window.dispatchEvent(
      new MessageEvent("message", {
        data: messageData,
        origin: window.location.origin,
      }),
    );
  }

  responses: MockResponses = { ...DEFAULT_MOCK_CORE_RESPONSES };
  responseHandlers: MockResponseHandlers = this.engineHandlers();
  chatResponse: ChatMessage[] = DEFAULT_CHAT_RESPONSE;
  chatStreamDelay: number = 0;
  setChatResponseText(text: string): void {
    this.chatResponse = [
      {
        role: "assistant",
        content: text,
      },
    ];
  }

  async *llmStreamChat(
    msg: ToCoreProtocol["llm/streamChat"][0],
    cancelToken: AbortSignal,
  ): AsyncGenerator<ChatMessage[], PromptLog | undefined> {
    for (const response of this.chatResponse) {
      if (cancelToken.aborted) {
        console.log("MockIdeMessenger: Stream aborted");
        return undefined;
      }
      console.log(
        "MockIdeMessenger: Yielding chunk",
        JSON.stringify(response, null, 2),
      );
      yield [response];
      if (this.chatStreamDelay > 0) {
        await new Promise((resolve) =>
          setTimeout(resolve, this.chatStreamDelay),
        );
      }
    }
    return undefined;
  }

  post<T extends keyof FromWebviewProtocol>(
    messageType: T,
    data: FromWebviewProtocol[T][0],
    messageId?: string,
    attempt?: number,
  ): void {}

  async request<T extends keyof FromWebviewProtocol>(
    messageType: T,
    data: FromWebviewProtocol[T][0],
  ): Promise<WebviewSingleProtocolMessage<T>> {
    if (this.responseHandlers[messageType]) {
      const content = await this.responseHandlers[messageType](data);
      return {
        status: "success",
        content,
        done: true,
      };
    }
    if (messageType in this.responses) {
      const content = this.responses[messageType];
      return {
        status: "success",
        content,
        done: true,
      };
    }
    console.error(messageType);
    throw new Error(
      "MockIdeMessenger: No response handler or response defined for " +
        messageType,
    );
  }

  respond<T extends keyof ToWebviewProtocol>(
    messageType: T,
    data: ToWebviewProtocol[T][1],
    messageId: string,
  ): void {}

  async *streamRequest<T extends keyof FromWebviewProtocol>(
    messageType: T,
    data: FromWebviewProtocol[T][0],
    cancelToken?: AbortSignal,
  ): AsyncGenerator<
    GeneratorYieldType<FromWebviewProtocol[T][1]>[],
    GeneratorReturnType<FromWebviewProtocol[T][1]> | undefined
  > {
    return undefined;
  }

  resetMocks(): void {
    this.responses = { ...DEFAULT_MOCK_CORE_RESPONSES };
    this.responseHandlers = this.engineHandlers();
    this.chatResponse = DEFAULT_CHAT_RESPONSE;
    this.chatStreamDelay = 0;
    this.sessions.clear();
  }
}
