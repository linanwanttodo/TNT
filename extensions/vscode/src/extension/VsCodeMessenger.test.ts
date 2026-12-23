import { beforeEach, describe, expect, it, vi } from "vitest";

/**
 * Wiring tests for the composer streaming handlers.
 *
 * Regression: the polish/optimize handlers are `async function*` and the
 * webview protocol invokes handlers as bare functions, so `this` inside
 * them was undefined. Their `finally { this.composerAborts.delete(...) }`
 * threw a TypeError at the end of every call — the streamed result was
 * discarded and the abort registry leaked the entry. These tests drive
 * the real registered handlers exactly the way the protocol does (bare
 * call, iterate the generator) and assert the result comes back and the
 * registry is empty afterwards.
 */

const sideCalls = vi.hoisted(() => ({
  polishImpl: undefined as
    | ((text: string, signal: AbortSignal) => AsyncGenerator<string, void>)
    | undefined,
  optimizeImpl: undefined as
    | ((
        text: string,
        mode: string | undefined,
        signal: AbortSignal,
      ) => AsyncGenerator<string, void>)
    | undefined,
  signals: [] as AbortSignal[],
}));

vi.mock("vscode", () => ({
  commands: { executeCommand: vi.fn() },
  window: {},
  workspace: { workspaceFolders: undefined },
  Uri: { joinPath: vi.fn(), parse: vi.fn() },
  env: { openExternal: vi.fn() },
  Range: class {},
  Position: class {},
}));
vi.mock("core/config/ConfigHandler", () => ({ ConfigHandler: class {} }));
vi.mock("core/data/log", () => ({
  DataLogger: { getInstance: () => ({ logDevData: async () => {} }) },
}));
vi.mock("core/edit/constants", () => ({ EDIT_MODE_STREAM_ID: "edit" }));
vi.mock("core/protocol", () => ({}));
vi.mock("core/util/history", () => ({
  default: { load: vi.fn(), save: vi.fn() },
}));
vi.mock("core/protocol/coreWebview", () => ({}));
vi.mock("core/protocol/ide", () => ({}));
vi.mock("core/protocol/ideCore", () => ({}));
vi.mock("core/protocol/messenger", () => ({}));
vi.mock("core/protocol/passThrough", () => ({
  CORE_TO_WEBVIEW_PASS_THROUGH: [],
  WEBVIEW_TO_CORE_PASS_THROUGH: [],
}));
vi.mock("core/util/messageContent", () => ({
  stripImages: (x: unknown) => x,
}));
vi.mock("../apply", () => ({ ApplyManager: class {} }));
vi.mock("../diff/vertical/manager", () => ({
  VerticalDiffManager: class {},
}));
vi.mock("../engine/VsCodeEngineHost", () => ({
  configuredModelDescriptions: () => [],
  startVsCodeEngineTurn: vi.fn(),
  llmApiFor: vi.fn(),
  modelConfigFor: vi.fn(),
  VSCODE_ENGINE_TOOLS: [],
}));
vi.mock("../composer/composerSideCalls", () => ({
  transcribeSegment: async () => ({ text: "" }),
  suggestNextStep: async () => ({}),
  polishVoiceText: (
    _deps: unknown,
    text: string,
    signal: AbortSignal,
  ): AsyncGenerator<string, void> => {
    sideCalls.signals.push(signal);
    return sideCalls.polishImpl!(text, signal);
  },
  optimizePromptText: (
    _deps: unknown,
    text: string,
    mode: string | undefined,
    signal: AbortSignal,
  ): AsyncGenerator<string, void> => {
    sideCalls.signals.push(signal);
    return sideCalls.optimizeImpl!(text, mode, signal);
  },
}));
vi.mock("../plugins/registerPluginContributions", () => ({
  listInstalledPlugins: async () => [],
}));
vi.mock("../settings/registerSettings", () => ({
  registerSettingsHost: vi.fn(),
}));
vi.mock("../commands/hostCommands", () => ({
  listHostCommands: () => [],
  executeHostCommand: vi.fn(),
  selectSessionModel: vi.fn(),
  sessionToMarkdown: vi.fn(),
}));
vi.mock("../quickEdit/AddCurrentSelection", () => ({
  addCurrentSelectionToEdit: async () => {},
}));
vi.mock("../quickEdit/EditDecorationManager", () => ({
  default: class {},
}));
vi.mock("../util/errorHandling", () => ({
  handleLLMError: async () => {},
}));
vi.mock("../util/tutorial", () => ({ showTutorial: async () => {} }));
vi.mock("../util/vscode", () => ({ getExtensionUri: vi.fn() }));
vi.mock("../VsCodeIde", () => ({ VsCodeIde: class {} }));
vi.mock("../webviewProtocol", () => ({
  VsCodeWebviewProtocol: class {},
}));
vi.mock("./VsCodeExtension", () => ({ VsCodeExtension: class {} }));

import { VsCodeMessenger } from "./VsCodeMessenger";

type Handler = (msg: {
  messageId: string;
  data: Record<string, unknown>;
}) => unknown;

function makeMessenger() {
  const handlers = new Map<string, Handler>();
  const webviewProtocol = {
    on: (type: string, handler: Handler) => {
      handlers.set(type, handler);
    },
    send: vi.fn(),
    request: vi.fn(),
  };
  const messenger = new VsCodeMessenger(
    { externalOn: vi.fn(), externalRequest: vi.fn() } as never,
    webviewProtocol as never,
    {} as never,
    Promise.resolve({}) as never,
    Promise.resolve({
      loadConfig: async () => ({
        config: { selectedModelByRole: {} },
      }),
    }) as never,
    {} as never,
    { subscriptions: [] } as never,
    {} as never,
  );
  const registry = (
    messenger as unknown as {
      composerAborts: Map<string, AbortController>;
    }
  ).composerAborts;
  return { handlers, registry };
}

async function collect(gen: AsyncGenerator<string, void>): Promise<string[]> {
  const chunks: string[] = [];
  for await (const chunk of gen) {
    chunks.push(chunk);
  }
  return chunks;
}

beforeEach(() => {
  sideCalls.signals = [];
  sideCalls.polishImpl = async function* () {
    yield "pol";
    yield "ished";
  };
  sideCalls.optimizeImpl = async function* () {
    yield "opt";
    yield "imized";
  };
});

describe("composer handler wiring", () => {
  it("optimize handler returns the streamed result and clears the abort registry", async () => {
    const { handlers, registry } = makeMessenger();
    const handler = handlers.get("composer/optimizePrompt")!;
    // Bare call, exactly like the webview protocol: no receiver.
    const gen = handler({
      messageId: "m-opt",
      data: { text: "fix bug", mode: "agent" },
    }) as AsyncGenerator<string, void>;
    const chunks = await collect(gen);
    expect(chunks).toEqual(["opt", "imized"]);
    expect(registry.size).toBe(0);
  });

  it("polish handler returns the streamed result and clears the abort registry", async () => {
    const { handlers, registry } = makeMessenger();
    const handler = handlers.get("composer/polishVoice")!;
    const gen = handler({
      messageId: "m-pol",
      data: { text: "um fix bug" },
    }) as AsyncGenerator<string, void>;
    const chunks = await collect(gen);
    expect(chunks).toEqual(["pol", "ished"]);
    expect(registry.size).toBe(0);
  });

  it("registers the call while in flight and the abort message cancels it", async () => {
    sideCalls.optimizeImpl = async function* (_text, _mode, signal) {
      await new Promise<never>((_resolve, reject) => {
        signal.addEventListener("abort", () =>
          reject(new DOMException("Aborted", "AbortError")),
        );
      });
      yield "never";
    };
    const { handlers, registry } = makeMessenger();
    const handler = handlers.get("composer/optimizePrompt")!;
    const gen = handler({
      messageId: "m-abort",
      data: { text: "fix bug", mode: undefined },
    }) as AsyncGenerator<string, void>;
    const pending = gen.next();
    // Let the handler reach the side call and register its controller.
    await vi.waitFor(() => {
      expect(registry.size).toBe(1);
      expect(sideCalls.signals).toHaveLength(1);
    });
    expect(sideCalls.signals[0].aborted).toBe(false);

    handlers.get("abort")!({ messageId: "m-abort", data: {} });

    await expect(pending).rejects.toMatchObject({ name: "AbortError" });
    expect(sideCalls.signals[0].aborted).toBe(true);
    expect(registry.size).toBe(0);
  });

  it("clears the registry when the side call throws", async () => {
    sideCalls.polishImpl = async function* () {
      yield "partial";
      throw new Error("model exploded");
    };
    const { handlers, registry } = makeMessenger();
    const handler = handlers.get("composer/polishVoice")!;
    const gen = handler({
      messageId: "m-err",
      data: { text: "hi" },
    }) as AsyncGenerator<string, void>;
    await expect(collect(gen)).rejects.toThrow("model exploded");
    expect(registry.size).toBe(0);
  });
});
