import fs from "fs";
import os from "os";
import path from "path";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const testState = vi.hoisted(() => ({
  sessionsDir: "",
  stored: new Map<string, any>(),
  vscode: {
    workspaceFolders: undefined as
      Array<{ uri: { fsPath: string } }> | undefined,
  },
}));

vi.mock("vscode", () => ({
  commands: { executeCommand: vi.fn() },
  window: {},
  workspace: {
    get workspaceFolders() {
      return testState.vscode.workspaceFolders;
    },
    set workspaceFolders(value) {
      testState.vscode.workspaceFolders = value;
    },
    getConfiguration: vi.fn(() => ({
      inspect: (key: string) => {
        if (key === "kernels") {
          return {
            globalValue: [
              {
                id: "mock",
                name: "Mock Agent",
                command: process.execPath,
                args: [path.join(__dirname, "../acp/mockAgent.mjs")],
              },
            ],
          };
        }
        if (key === "disabledKernels") {
          return { globalValue: [] };
        }
        return undefined;
      },
      update: vi.fn(async () => undefined),
    })),
  },
  Uri: { joinPath: vi.fn(), parse: vi.fn(), file: vi.fn() },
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
  default: {
    load: vi.fn((sessionId: string) => {
      const session = testState.stored.get(sessionId);
      if (!session) {
        throw new Error("missing");
      }
      return structuredClone(session);
    }),
    save: vi.fn((session: any) => {
      testState.stored.set(session.sessionId, structuredClone(session));
      fs.mkdirSync(testState.sessionsDir, { recursive: true });
      fs.writeFileSync(
        path.join(testState.sessionsDir, `${session.sessionId}.json`),
        JSON.stringify(session),
      );
    }),
  },
}));
vi.mock("core/util/paths", () => ({
  getSessionFilePath: (sessionId: string) =>
    path.join(testState.sessionsDir, `${sessionId}.json`),
}));
vi.mock("core/util/sessionLease", () => ({
  SESSION_LEASE_HEARTBEAT_MS: 10_000,
  defaultSessionLeaseStore: () => ({
    acquire: (_sessionId: string, ownerId: string) => ({
      ok: true,
      lease: {
        sessionId: "_",
        ownerId,
        pid: process.pid,
        acquiredAt: Date.now(),
        heartbeatAt: Date.now(),
        expiresAt: Date.now() + 30_000,
      },
    }),
    foreignHolder: () => null,
    refresh: () => ({}),
    release: () => undefined,
    listLive: () => [],
  }),
}));
vi.mock("core/protocol/coreWebview", () => ({}));
vi.mock("core/protocol/ide", () => ({}));
vi.mock("core/protocol/ideCore", () => ({}));
vi.mock("core/protocol/messenger", () => ({}));
vi.mock("core/protocol/passThrough", () => ({
  CORE_TO_WEBVIEW_PASS_THROUGH: [],
  WEBVIEW_TO_CORE_PASS_THROUGH: ["history/save"],
}));
vi.mock("core/util/messageContent", () => ({
  stripImages: (x: unknown) => x,
}));
vi.mock("../apply", () => ({ ApplyManager: class {} }));
vi.mock("../diff/vertical/manager", () => ({
  VerticalDiffManager: class {},
}));
vi.mock("../engine/VsCodeEngineHost", () => ({
  compactVsCodeEngineHistory: vi.fn(),
  createVsCodePermissionEngine: vi.fn(),
  startVsCodeEngineTurn: vi.fn(),
  llmApiFor: vi.fn(),
  modelConfigFor: vi.fn(),
  VSCODE_ENGINE_TOOLS: [],
}));
vi.mock("../composer/composerSideCalls", () => ({
  transcribeSegment: async () => ({ text: "" }),
  suggestNextStep: async () => ({}),
  polishVoiceText: () => undefined,
  optimizePromptText: () => undefined,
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

import historyManager from "core/util/history";
import type { Session } from "core";
import type { AgentEvent } from "core/protocol/agentEvents";

import { sessionOwnership } from "../agentWindow/agentWindowState";
import { VsCodeMessenger } from "./VsCodeMessenger";

type Handler = (msg: {
  messageId: string;
  data: Record<string, any>;
  senderSurface?: "sidebar" | "agentWindow";
}) => unknown;

function makeMessenger() {
  const handlers = new Map<string, Handler>();
  const sent: AgentEvent[] = [];
  const webviewProtocol = {
    on: (type: string, handler: Handler) => {
      handlers.set(type, handler);
    },
    send: vi.fn((type: string, data: unknown) => {
      if (type === "agent/event") {
        sent.push(data as AgentEvent);
      }
    }),
    broadcast: vi.fn(),
    request: vi.fn(),
  };
  const messenger = new VsCodeMessenger(
    {
      externalOn: vi.fn(),
      externalRequest: vi.fn(async () => undefined),
    } as never,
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
  return { messenger, handlers, sent };
}

let workspace: string;
let messenger: ReturnType<typeof makeMessenger>;

beforeEach(() => {
  testState.sessionsDir = fs.mkdtempSync(
    path.join(os.tmpdir(), "tnt-messenger-sessions-"),
  );
  testState.stored.clear();
  workspace = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-messenger-ws-"));
  testState.vscode.workspaceFolders = [{ uri: { fsPath: workspace } }];
  (historyManager.save as ReturnType<typeof vi.fn>).mockClear();
  messenger = makeMessenger();
});

afterEach(() => {
  messenger.messenger["acpHost"].disposeAll();
  sessionOwnership.releaseAll("sidebar");
  sessionOwnership.releaseAll("agentWindow");
  testState.vscode.workspaceFolders = undefined;
  fs.rmSync(testState.sessionsDir, { recursive: true, force: true });
  fs.rmSync(workspace, { recursive: true, force: true });
});

describe("external ACP runTurn saves", () => {
  it("applies deferred and stale GUI saves like the native path", async () => {
    const sessionId = "acp-save-1";
    await messenger.handlers.get("acp/openSession")!({
      messageId: "open",
      data: { sessionId, kernelId: "mock" },
      senderSurface: "sidebar",
    });

    const turnPromise = messenger.handlers.get("agent/runTurn")!({
      messageId: "turn",
      data: {
        sessionId,
        history: [
          { message: { role: "user", content: "hi" }, contextItems: [] },
        ],
        mode: "default",
        agentMode: "agent",
      },
      senderSurface: "sidebar",
    });
    await vi.waitFor(() => {
      expect(
        messenger.sent.some((event) => event.type === "permission.requested"),
      ).toBe(true);
    });

    // A GUI background save landing mid-turn is deferred, not written.
    await messenger.handlers.get("history/save")!({
      messageId: "save-mid",
      data: {
        sessionId,
        title: "Generated title",
        mode: "chat",
        history: [{ message: { role: "user", content: "hi" } }],
      },
      senderSurface: "sidebar",
    });
    expect(testState.stored.get(sessionId)).toBeUndefined();

    const permission = messenger.sent.find(
      (event) => event.type === "permission.requested",
    );
    expect(permission).toBeDefined();
    if (permission?.type === "permission.requested") {
      await messenger.handlers.get("agent/permissionResponse")!({
        messageId: "perm",
        data: {
          sessionId,
          requestId: permission.requestId,
          approved: true,
        },
        senderSurface: "sidebar",
      });
    }

    const turnResult = (await turnPromise) as {
      turnId: string;
      history: unknown[];
    };
    const saved = testState.stored.get(sessionId) as Session;
    expect(saved.history).toEqual(turnResult.history);
    expect(saved.title).toBe("Generated title");
    expect(saved.mode).toBe("chat");

    const finalized = (
      messenger.messenger as unknown as {
        finalizedTurns: Map<string, { history: unknown }>;
      }
    ).finalizedTurns.get(sessionId);
    expect(finalized?.history).toEqual(turnResult.history);

    // The same stale GUI copy landing after the turn only contributes
    // metadata, not its older history.
    sessionOwnership.noteDisplayed("other-session", "sidebar");
    await messenger.handlers.get("history/save")!({
      messageId: "save-late",
      data: {
        sessionId,
        title: "Renamed later",
        history: [
          { message: { role: "user", content: "hi" }, contextItems: [] },
        ],
      },
      senderSurface: "sidebar",
    });
    const afterLate = testState.stored.get(sessionId) as Session;
    expect(afterLate.history).toEqual(turnResult.history);
    expect(afterLate.title).toBe("Renamed later");
  });
});
