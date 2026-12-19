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
import { IIdeMessenger } from "./IdeMessenger";
import { getSettingsMirror } from "../util/settingsMirror";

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
  "settings/get": async () => {
    const mirror = getSettingsMirror();
    return {
      settings: mirror.settings,
      sources: mirror.sources,
      layers: mirror.layers,
      ...(mirror.errors.length > 0 ? { errors: mirror.errors } : {}),
    };
  },
  "settings/update": async () => {
    const mirror = getSettingsMirror();
    return {
      settings: mirror.settings,
      sources: mirror.sources,
      layers: mirror.layers,
      ...(mirror.errors.length > 0 ? { errors: mirror.errors } : {}),
    };
  },
  "settings/reportLocalStorage": async () => ({ applied: [], ignored: [] }),
  "settings/setSecret": async () => ({ stored: true as const }),
  "settings/saveModelSecret": async ({ modelName }) => {
    const mirror = getSettingsMirror();
    const models = (
      Array.isArray(mirror.settings.models) ? mirror.settings.models : []
    ).map((entry: any) =>
      entry?.name === modelName
        ? {
            ...entry,
            apiKey: { $secret: `model:${encodeURIComponent(modelName)}` },
          }
        : entry,
    );
    return {
      settings: { ...mirror.settings, models },
      sources: mirror.sources,
      layers: mirror.layers,
      secretName: `model:${encodeURIComponent(modelName)}`,
    };
  },
  "settings/addModel": async ({ model, apiKey }) => {
    const mirror = getSettingsMirror();
    const secretName = `model:${encodeURIComponent(model.name)}`;
    const models = [
      ...(Array.isArray(mirror.settings.models) ? mirror.settings.models : []),
      { ...model, ...(apiKey ? { apiKey: { $secret: secretName } } : {}) },
    ];
    return {
      settings: { ...mirror.settings, models },
      sources: mirror.sources,
      layers: mirror.layers,
      modelName: model.name,
      ...(apiKey ? { secretName } : {}),
    };
  },
  "settings/deleteModel": async ({ modelName }) => {
    const mirror = getSettingsMirror();
    const models = (
      Array.isArray(mirror.settings.models) ? mirror.settings.models : []
    ).filter((entry: any) => entry?.name !== modelName);
    return {
      settings: { ...mirror.settings, models },
      sources: mirror.sources,
      layers: mirror.layers,
      modelName,
    };
  },
  "settings/openEditor": async () => undefined,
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
