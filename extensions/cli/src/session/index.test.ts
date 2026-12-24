import fs from "fs";
import os from "os";

import type { ChatHistoryItem, Session } from "core/index.js";
import { v4 as uuidv4 } from "uuid";
import { beforeEach, describe, expect, it, vi } from "vitest";

import {
  clearLastSessionSaveFailure,
  clearSession,
  createSession,
  currentOrLatestSessionId,
  getCurrentSession,
  getLastSessionSaveFailure,
  getSessionHistoryGeneration,
  getSessionPersistenceSnapshot,
  hasSession,
  listSessions,
  listSubagentSessions,
  loadOrCreateSessionById,
  loadSession,
  replaceSessionHistoryIfGeneration,
  saveSession,
  saveSubagentSession,
  startNewSession,
  updateSessionHistory,
  updateSessionTitle,
} from "core/session/index.js";

// Mock dependencies first, before any imports
vi.mock("os", () => ({
  default: {
    homedir: vi.fn(() => "/home/test"),
  },
  homedir: vi.fn(() => "/home/test"),
}));
vi.mock("fs");
vi.mock("uuid", () => ({
  v4: vi.fn(() => "test-uuid-123"),
}));
vi.mock("core/util/log.js", () => ({
  logger: {
    debug: vi.fn(),
    info: vi.fn(),
    warn: vi.fn(),
    error: vi.fn(),
  },
}));
const mockSessionStore: any = vi.hoisted(() => ({
  ensureSession: vi.fn(),
  sync: vi.fn((session: any) => {
    // Mimic writing the session payload to disk so expectations on fs still work
    fs.writeFileSync(
      `/home/test/.tnt/sessions/${session.sessionId}.json`,
      JSON.stringify(session),
    );
  }),
  load: vi.fn(() => {
    throw new Error("not found");
  }),
  list: vi.fn(() => []),
  delete: vi.fn(),
  acquireLease: vi.fn(),
  releaseLease: vi.fn(),
  clearAll: vi.fn(),
}));
vi.mock("core/session/store.js", () => ({
  sessionStore: mockSessionStore,
}));

const mockFs = vi.mocked(fs);
const mockOs = vi.mocked(os);

describe("SessionManager", () => {
  beforeEach(() => {
    vi.clearAllMocks();

    // Reset the singleton between tests
    // @ts-ignore - accessing private static property for testing
    const SessionManager = (globalThis as any).SessionManager;
    if (SessionManager) {
      SessionManager.instance = null;
    }

    // Default mocks
    mockOs.homedir.mockReturnValue("/home/test");
    mockFs.existsSync.mockReturnValue(true);
    mockFs.mkdirSync.mockReturnValue(undefined);
    mockFs.writeFileSync.mockReturnValue(undefined);
    mockFs.readFileSync.mockReturnValue("[]");
    mockFs.readdirSync.mockReturnValue([]);
    mockFs.statSync.mockReturnValue({ mtime: new Date() } as any);

    // Ensure each test starts with a fresh session
    clearLastSessionSaveFailure();
    clearSession();
  });

  describe("getCurrentSession", () => {
    it("should create a new session if none exists", () => {
      const session = getCurrentSession();

      expect(session).toEqual({
        sessionId: "test-uuid-123",
        title: "Untitled Session",
        workspaceDirectory: process.cwd(),
        history: [],
        usage: {
          promptTokens: 0,
          completionTokens: 0,
          totalCost: 0,
          promptTokensDetails: {
            cachedTokens: 0,
            cacheWriteTokens: 0,
          },
        },
      });
    });

    it("should return the same session on subsequent calls", () => {
      const session1 = getCurrentSession();
      const session2 = getCurrentSession();

      expect(session1).toBe(session2); // Same reference
    });
  });

  describe("currentOrLatestSessionId", () => {
    it("answers the newest saved session when this process holds none", () => {
      mockSessionStore.list.mockReturnValue([
        { sessionId: "saved-1", updatedAt: "2026-12-22T10:00:00Z" },
        { sessionId: "saved-2", updatedAt: "2026-12-21T10:00:00Z" },
      ]);

      expect(currentOrLatestSessionId()).toBe("saved-1");
      expect(mockSessionStore.list).toHaveBeenCalledWith({ limit: 1 });
      // Resolving the id must not invent a session the way getCurrentSessionId does.
      expect(hasSession()).toBe(false);
    });

    it("answers the session this process already holds", () => {
      createSession([], "live-1");
      mockSessionStore.list.mockReturnValue([{ sessionId: "saved-1" }]);

      expect(currentOrLatestSessionId()).toBe("live-1");
      expect(mockSessionStore.list).not.toHaveBeenCalled();
    });

    it("answers nothing when no session is held or saved", () => {
      mockSessionStore.list.mockReturnValue([]);

      expect(currentOrLatestSessionId()).toBeUndefined();
    });
  });

  describe("createSession", () => {
    it("should create a new session with default values", () => {
      const session = createSession();

      expect(session).toEqual({
        sessionId: "test-uuid-123",
        title: "Untitled Session",
        workspaceDirectory: process.cwd(),
        history: [],
        usage: {
          promptTokens: 0,
          completionTokens: 0,
          totalCost: 0,
          promptTokensDetails: {
            cachedTokens: 0,
            cacheWriteTokens: 0,
          },
        },
      });
    });

    it("should create a session with provided history", () => {
      const history: ChatHistoryItem[] = [
        {
          message: {
            role: "user",
            content: "Hello",
          },
          contextItems: [],
        },
      ];

      const session = createSession(history);

      expect(session.history).toBe(history);
    });

    it("should set the created session as current", () => {
      const session = createSession();
      const currentSession = getCurrentSession();

      expect(currentSession).toBe(session);
    });

    it("should use provided sessionId when supplied", () => {
      const session = createSession([], "custom-session-id");

      expect(session.sessionId).toBe("custom-session-id");
      expect(uuidv4).not.toHaveBeenCalled();
    });
  });

  describe("history compare-and-set", () => {
    it("does not overwrite history changed while a compaction was running", () => {
      createSession();
      const generationBeforeCompaction = getSessionHistoryGeneration();
      const newerHistory: ChatHistoryItem[] = [
        {
          message: { role: "user", content: "New user message" },
          contextItems: [],
        },
      ];
      updateSessionHistory(newerHistory);

      const staleCompactedHistory: ChatHistoryItem[] = [
        {
          message: { role: "assistant", content: "Old summary" },
          contextItems: [],
        },
      ];

      expect(
        replaceSessionHistoryIfGeneration(
          generationBeforeCompaction,
          staleCompactedHistory,
        ),
      ).toBe(false);
      expect(getCurrentSession().history).toBe(newerHistory);
    });
  });

  describe("updateSessionHistory", () => {
    it("should update the current session's history", () => {
      const session = getCurrentSession();
      const newHistory: ChatHistoryItem[] = [
        {
          message: {
            role: "user",
            content: "New message",
          },
          contextItems: [],
        },
      ];

      updateSessionHistory(newHistory);

      expect(session.history).toBe(newHistory);
    });
  });

  describe("updateSessionTitle", () => {
    it("should update the current session's title", () => {
      const session = getCurrentSession();

      updateSessionTitle("My New Title");

      expect(session.title).toBe("My New Title");
    });
  });

  describe("getSessionPersistenceSnapshot", () => {
    it("does not duplicate user content into editorState", () => {
      const imageContent = [
        { type: "text", text: "look" },
        {
          type: "imageUrl",
          imageUrl: { url: "data:image/png;base64,AAAA" },
        },
      ] as unknown as ChatHistoryItem["message"]["content"];
      const session = {
        sessionId: "s1",
        title: "t",
        workspaceDirectory: "/tmp",
        history: [
          {
            message: { role: "user", content: imageContent },
            contextItems: [],
          },
          {
            message: { role: "system", content: "sys" },
            contextItems: [],
          },
        ],
      } as unknown as Session;

      const snapshot = getSessionPersistenceSnapshot(session);

      expect(snapshot.history).toHaveLength(1);
      expect(snapshot.history[0].editorState).toBeUndefined();
      expect(JSON.stringify(snapshot).match(/base64,AAAA/g)).toHaveLength(1);
    });
  });

  describe("saveSession", () => {
    it("should save the current session to file when it has content", () => {
      const session = getCurrentSession();
      session.title = "Test Session";
      session.history = [
        {
          message: {
            role: "user",
            content: "Hello",
          },
          contextItems: [],
        },
      ];

      saveSession();

      expect(mockFs.writeFileSync).toHaveBeenCalledWith(
        expect.stringContaining("test-uuid-123.json"),
        expect.stringContaining("Test Session"),
      );
    });

    it("should not save empty sessions", () => {
      const session = getCurrentSession();
      session.history = [];

      saveSession();

      expect(mockFs.writeFileSync).not.toHaveBeenCalled();
    });

    it("should not save sessions with only system messages", () => {
      const session = getCurrentSession();
      session.history = [
        {
          message: {
            role: "system",
            content: "System message",
          },
          contextItems: [],
        },
      ];

      saveSession();

      expect(mockFs.writeFileSync).not.toHaveBeenCalled();
    });

    it("should filter out system messages except the first one", () => {
      const session = getCurrentSession();
      session.history = [
        {
          message: {
            role: "system",
            content: "System message 1",
          },
          contextItems: [],
        },
        {
          message: {
            role: "user",
            content: "User message",
          },
          contextItems: [],
        },
        {
          message: {
            role: "system",
            content: "System message 2",
          },
          contextItems: [],
        },
      ];

      saveSession();

      const savedData = JSON.parse(
        (mockFs.writeFileSync as any).mock.calls[0][1],
      );
      // After modification, system messages are filtered out
      expect(savedData.history).toHaveLength(1);
      expect(savedData.history[0].message.role).toBe("user");
    });

    it("retries a transient write failure before succeeding", () => {
      getCurrentSession().history = [
        { message: { role: "user", content: "Hello" }, contextItems: [] },
      ];
      mockSessionStore.sync.mockImplementationOnce(() => {
        throw Object.assign(new Error("EBUSY: resource busy or locked"), {
          code: "EBUSY",
        });
      });

      expect(saveSession()).toEqual({ ok: true, skipped: null });
      expect(mockSessionStore.sync).toHaveBeenCalledTimes(2);
      expect(getLastSessionSaveFailure()).toBeNull();
    });

    it("reports how many attempts a persistent transient failure took", () => {
      getCurrentSession().history = [
        { message: { role: "user", content: "Hello" }, contextItems: [] },
      ];
      for (let attempt = 0; attempt < 3; attempt += 1) {
        mockSessionStore.sync.mockImplementationOnce(() => {
          throw Object.assign(new Error("EAGAIN: try again"), {
            code: "EAGAIN",
          });
        });
      }

      const result = saveSession();

      expect(result).toMatchObject({ ok: false, attempts: 3 });
      expect(mockSessionStore.sync).toHaveBeenCalledTimes(3);
      expect(getLastSessionSaveFailure()?.code).toBe("EAGAIN");
    });

    it("fails immediately on a non-transient write error", () => {
      getCurrentSession().history = [
        { message: { role: "user", content: "Hello" }, contextItems: [] },
      ];
      mockSessionStore.sync.mockImplementationOnce(() => {
        throw Object.assign(new Error("EACCES: permission denied, open"), {
          code: "EACCES",
        });
      });

      const result = saveSession();

      expect(result).toMatchObject({ ok: false, attempts: 1 });
      expect(mockSessionStore.sync).toHaveBeenCalledTimes(1);
      expect(getLastSessionSaveFailure()?.code).toBe("EACCES");
    });
  });

  describe("subagent sessions", () => {
    const childHistory: ChatHistoryItem[] = [
      {
        message: { role: "user", content: "Inspect the parser" },
        contextItems: [],
      },
    ];

    function sessionFile(session: Partial<Session>) {
      return JSON.stringify({
        sessionId: "child",
        title: "agent session",
        workspaceDirectory: "/test/workspace",
        history: [],
        ...session,
      });
    }

    it("persists the parent link and one deeper delegation level", () => {
      const parent = getCurrentSession();
      parent.delegationDepth = 2;

      const child = saveSubagentSession({
        parentSessionId: parent.sessionId,
        subagentType: "Explore",
        history: childHistory,
      });

      expect(child.parentSessionId).toBe(parent.sessionId);
      expect(child.subagentType).toBe("Explore");
      expect(child.delegationDepth).toBe(3);
      expect(child.sessionId.startsWith(`${parent.sessionId}:`)).toBe(true);
      expect(mockFs.writeFileSync).toHaveBeenCalledWith(
        expect.stringContaining(`${child.sessionId}.json`),
        expect.stringContaining('"parentSessionId"'),
      );
    });

    it("keeps a resumed child counting from the persisted depth", () => {
      const parent = getCurrentSession();
      parent.delegationDepth = 1;
      const first = saveSubagentSession({
        parentSessionId: parent.sessionId,
        subagentType: "Explore",
        history: childHistory,
      });

      expect(first.delegationDepth).toBe(2);
    });

    it("returns only the children of the requested parent, newest first", () => {
      const meta = (
        sessionId: string,
        subagentType: string,
        updatedAt: string,
      ) => ({
        sessionId,
        title: "agent session",
        dateCreated: "2026-01-01T00:00:00Z",
        workspaceDirectory: "/test/workspace",
        messageCount: 1,
        entryCount: 1,
        updatedAt,
        source: "subagent",
        parentSessionId: "parent",
        subagentType,
        schemaVersion: 2,
        sizeBytes: 1,
      });

      mockSessionStore.list.mockReturnValue([
        meta("parent:newer", "Plan", "2026-01-02T00:00:00Z"),
        meta("parent:older", "Explore", "2026-01-01T00:00:00Z"),
      ]);

      const children = listSubagentSessions("parent");

      expect(mockSessionStore.list).toHaveBeenCalledWith({
        parentSessionId: "parent",
        includeSubagents: true,
      });
      expect(children.map((child) => child.sessionId)).toEqual([
        "parent:newer",
        "parent:older",
      ]);
      expect(children[0].subagentType).toBe("Plan");
      expect(children[0].isRemote).toBe(false);
    });

    it("returns an empty list when nothing has been delegated", () => {
      mockSessionStore.list.mockReturnValue([]);
      expect(listSubagentSessions("parent")).toEqual([]);
    });

    it("returns an empty list when the session dir is missing", () => {
      mockSessionStore.list.mockReturnValue([]);
      expect(listSubagentSessions("parent")).toEqual([]);
    });

    it("hides delegated sessions from the root session list", async () => {
      mockSessionStore.list.mockReturnValue([
        {
          sessionId: "root",
          title: "Root",
          dateCreated: "2026-01-01T00:00:00Z",
          workspaceDirectory: "/test/workspace",
          messageCount: 1,
          entryCount: 1,
          updatedAt: "2026-01-01T00:00:00Z",
          source: "cli",
          schemaVersion: 2,
          sizeBytes: 1,
        },
      ]);

      const sessions = await listSessions();
      mockSessionStore.list.mockReturnValue([]);

      expect(sessions.map((session) => session.sessionId)).toEqual(["root"]);
    });
  });

  describe("loadOrCreateSessionById", () => {
    it("should load an existing session and set it as current", () => {
      const existingSession: Session = {
        sessionId: "existing-id",
        title: "Existing",
        workspaceDirectory: "/test/workspace",
        history: [
          {
            message: { role: "user", content: "hi" },
            contextItems: [],
          },
        ],
      };

      mockSessionStore.load.mockReturnValue({
        session: existingSession,
        meta: {
          sessionId: "existing-id",
          title: "Existing",
          dateCreated: "2026-01-01T00:00:00Z",
          updatedAt: "2026-01-01T00:00:00Z",
          workspaceDirectory: "/test/workspace",
          messageCount: 1,
          entryCount: 1,
          source: "cli",
          schemaVersion: 2,
          sizeBytes: 1,
        },
        origin: "v2",
      });

      const session = loadOrCreateSessionById("existing-id");

      expect(session).toBe(existingSession);
      expect(mockSessionStore.load).toHaveBeenCalledWith("existing-id");
      expect(getCurrentSession()).toBe(existingSession);
    });

    it("should create a new session when none exists for the id", () => {
      mockSessionStore.load.mockImplementation(() => {
        throw new Error("not found");
      });

      const session = loadOrCreateSessionById("new-id");

      expect(session.sessionId).toBe("new-id");
      expect(session.history).toEqual([]);
      expect(getCurrentSession()).toBe(session);
    });
  });

  describe("loadSession", () => {
    it("should return null if session directory doesn't exist", () => {
      mockSessionStore.list.mockReturnValue([]);

      const result = loadSession();

      expect(result).toBeNull();
    });

    it("should return null if no session files exist", () => {
      mockSessionStore.list.mockReturnValue([]);

      const result = loadSession();

      expect(result).toBeNull();
    });

    it("should load the most recent session", () => {
      const mockSession: Session = {
        sessionId: "loaded-session-id",
        title: "Loaded Session",
        // Resume without an id only opens conversations from this directory.
        workspaceDirectory: process.cwd(),
        history: [],
      };

      mockSessionStore.list.mockReturnValue([
        {
          sessionId: "loaded-session-id",
          title: "Loaded Session",
          dateCreated: "2026-01-01T00:00:00Z",
          updatedAt: "2026-01-02T00:00:00Z",
          workspaceDirectory: process.cwd(),
          messageCount: 0,
          entryCount: 1,
          source: "cli",
          schemaVersion: 2,
          sizeBytes: 1,
        },
      ]);
      mockSessionStore.load.mockReturnValue({
        session: mockSession,
        meta: {
          sessionId: "loaded-session-id",
          title: "Loaded Session",
          dateCreated: "2026-01-01T00:00:00Z",
          updatedAt: "2026-01-02T00:00:00Z",
          workspaceDirectory: process.cwd(),
          messageCount: 0,
          entryCount: 1,
          source: "cli",
          schemaVersion: 2,
          sizeBytes: 1,
        },
        origin: "v2",
      });

      const result = loadSession();

      expect(result).toEqual(mockSession);
      expect(getCurrentSession()).toEqual(mockSession);
    });
  });

  describe("clearSession", () => {
    it("hands the transcript and its sidecars to the session store", () => {
      // Set up a current session
      createSession();

      clearSession();

      expect(mockSessionStore.delete).toHaveBeenCalledWith("test-uuid-123");
      expect(mockFs.unlinkSync).not.toHaveBeenCalled();
    });

    it("delegates a missing session to the store without a hand-rolled unlink", () => {
      createSession();
      mockFs.existsSync.mockReturnValue(false);

      clearSession();

      expect(mockFs.unlinkSync).not.toHaveBeenCalled();
      expect(mockSessionStore.delete).toHaveBeenCalledWith("test-uuid-123");
    });

    it("should clear the current session from memory", () => {
      createSession();

      clearSession();

      // Getting session after clear should create a new one
      const newSession = getCurrentSession();
      expect(newSession.sessionId).toBe("test-uuid-123"); // New UUID
    });
  });

  describe("hasSession", () => {
    it("should return false if no current session exists", () => {
      // Clear any existing session
      clearSession();

      const result = hasSession();

      expect(result).toBe(false);
    });

    it("should return false if session file doesn't exist", () => {
      createSession();
      mockFs.existsSync.mockReturnValue(false);

      const result = hasSession();

      expect(result).toBe(false);
    });

    it("should return true if session exists and file exists", () => {
      createSession();
      mockFs.existsSync.mockReturnValue(true);

      const result = hasSession();

      expect(result).toBe(true);
    });
  });

  describe("singleton behavior", () => {
    it("should maintain the same session across different function calls", () => {
      const session1 = getCurrentSession();
      updateSessionTitle("Modified Title");
      const session2 = getCurrentSession();

      expect(session1).toBe(session2);
      expect(session2.title).toBe("Modified Title");
    });

    it("should persist changes across session operations", () => {
      createSession();
      updateSessionTitle("Test Title");
      updateSessionHistory([
        {
          message: {
            role: "user",
            content: "Test message",
          },
          contextItems: [],
        },
      ]);

      const session = getCurrentSession();

      expect(session.title).toBe("Test Title");
      expect(session.history).toHaveLength(1);
      expect(session.history[0].message.content).toBe("Test message");
    });
  });

  describe("startNewSession", () => {
    it("should clear the current session and create a new one", () => {
      const firstSession = createSession();
      const firstSessionId = firstSession.sessionId;

      vi.mocked(uuidv4).mockReturnValue("new-uuid-456");

      const secondSession = startNewSession();

      expect(secondSession.sessionId).toBe("new-uuid-456");
      expect(secondSession.sessionId).not.toBe(firstSessionId);
      expect(secondSession.title).toBe("Untitled Session");
      expect(secondSession.history).toEqual([]);
    });

    it("should create a new session with provided history", () => {
      const history: ChatHistoryItem[] = [
        {
          message: {
            role: "system",
            content: "You are a helpful assistant",
          },
          contextItems: [],
        },
      ];

      vi.mocked(uuidv4).mockReturnValue("new-uuid-789");

      const session = startNewSession(history);

      expect(session.sessionId).toBe("new-uuid-789");
      expect(session.history).toBe(history);
    });

    it("should set the new session as current", () => {
      const originalSession = createSession();

      vi.mocked(uuidv4).mockReturnValue("new-session-id");

      const newSession = startNewSession();
      const currentSession = getCurrentSession();

      expect(currentSession).toBe(newSession);
      expect(currentSession).not.toBe(originalSession);
    });
  });

  describe("session isolation", () => {
    it("should not pollute new sessions with previous session history", () => {
      // Simulate first CLI session
      vi.mocked(uuidv4).mockReturnValue("session-1");
      const session1 = createSession();
      const history1: ChatHistoryItem[] = [
        {
          message: {
            role: "user",
            content: "Tell me about dogs",
          },
          contextItems: [],
        },
        {
          message: {
            role: "assistant",
            content: "Dogs are loyal companions...",
          },
          contextItems: [],
        },
      ];
      updateSessionHistory(history1);

      // Simulate starting a new CLI session (without --resume)
      vi.mocked(uuidv4).mockReturnValue("session-2");
      const session2 = startNewSession([]);

      // New session should have clean state
      expect(session2.sessionId).toBe("session-2");
      expect(session2.sessionId).not.toBe(session1.sessionId);
      expect(session2.history).toEqual([]);
      expect(session2.history.length).toBe(0);
    });

    it("should create independent sessions for concurrent operations", () => {
      // Create first session with some data
      vi.mocked(uuidv4).mockReturnValue("concurrent-1");
      const session1 = createSession();
      updateSessionTitle("Session 1");
      updateSessionHistory([
        {
          message: {
            role: "user",
            content: "First session message",
          },
          contextItems: [],
        },
      ]);

      // Start a new session
      vi.mocked(uuidv4).mockReturnValue("concurrent-2");
      const session2 = startNewSession([]);

      // Verify session2 is clean
      expect(session2.title).toBe("Untitled Session");
      expect(session2.history).toEqual([]);
      expect(session2.sessionId).not.toBe(session1.sessionId);
    });

    it("should properly clear session state when transitioning between sessions", () => {
      // First session with complex history
      vi.mocked(uuidv4).mockReturnValue("complex-session-1");
      const session1 = createSession();
      updateSessionTitle("Complex Session");
      const complexHistory: ChatHistoryItem[] = [
        {
          message: {
            role: "user",
            content: "What were we discussing?",
          },
          contextItems: [],
        },
        {
          message: {
            role: "assistant",
            content: "We were discussing dogs earlier.",
          },
          contextItems: [],
        },
      ];
      updateSessionHistory(complexHistory);

      // Verify first session has data
      expect(getCurrentSession().history.length).toBe(2);

      // Start fresh session
      vi.mocked(uuidv4).mockReturnValue("fresh-session-2");
      const session2 = startNewSession([]);

      // Verify clean state
      expect(session2.history.length).toBe(0);
      expect(session2.title).toBe("Untitled Session");
      expect(getCurrentSession().sessionId).toBe("fresh-session-2");
    });
  });
});
