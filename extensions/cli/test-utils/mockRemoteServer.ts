import { Server } from "http";

import express from "express";
import type { ChatCompletionMessageParam } from "openai/resources.mjs";

export interface MockRemoteServerConfig {
  port?: number;
  responses?: string[];
  /** Require this bearer token on every route, like `tnt serve --token`. */
  token?: string;
  /** Characters streamed per tick; lower is faster for tests. */
  streamDelayMs?: number;
}

export interface MockPendingPermission {
  toolName: string;
  toolArgs: unknown;
  requestId: string;
  timestamp?: number;
  toolCallPreview?: unknown[];
}

export interface MockPermissionResponse {
  requestId: string;
  approved: boolean;
}

export class MockRemoteServer {
  private server: Server | null = null;
  private app: express.Application;
  private messages: ChatCompletionMessageParam[] = [];
  private responses: string[] = [];
  private currentResponseIndex = 0;
  private isProcessing = false;
  private streamInterval: NodeJS.Timeout | null = null;
  private pendingPermission: MockPendingPermission | null = null;
  private permissionResponses: MockPermissionResponse[] = [];
  private pauseCount = 0;
  private stateRequestCount = 0;
  private eventConnections = new Set<express.Response>();
  private streamDelayMs: number;
  private token?: string;

  constructor(config: MockRemoteServerConfig = {}) {
    this.app = express();
    this.app.use(express.json());
    this.responses = config.responses || ["Mock response"];
    this.streamDelayMs = config.streamDelayMs ?? 10;
    this.token = config.token;
    if (config.port) {
      // Kept for callers that pass the preferred port to the constructor; the
      // actual bind happens in start().
    }
    this.setupRoutes();
  }

  private setupRoutes() {
    if (this.token) {
      this.app.use((req, res, next) => {
        const header = req.headers.authorization;
        const queryToken =
          typeof req.query.token === "string" ? req.query.token : undefined;
        if (header === `Bearer ${this.token}` || queryToken === this.token) {
          next();
          return;
        }
        res.status(401).json({ error: "A valid serve token is required." });
      });
    }

    // GET /state - Return the current state
    this.app.get("/state", (req, res) => {
      this.stateRequestCount++;
      res.json(this.snapshot());
    });

    // GET /events - Stream engine events as SSE
    this.app.get("/events", (req, res) => {
      res.setHeader("Content-Type", "text/event-stream");
      res.setHeader("Cache-Control", "no-cache");
      res.setHeader("Connection", "keep-alive");
      res.flushHeaders?.();
      this.eventConnections.add(res);
      req.on("close", () => {
        this.eventConnections.delete(res);
      });
    });

    // POST /message - Handle new messages
    this.app.post("/message", (req, res) => {
      const { message } = req.body;

      if (!message) {
        return res.status(400).json({ error: "Message field is required" });
      }

      this.messages.push({
        role: "user",
        content: message,
      });
      this.broadcast("turn.started", {
        type: "turn.started",
        model: "mock-model",
        historyLength: this.messages.length,
        userInput: message,
      });

      this.processResponse();

      res.json({
        queued: true,
        position: 1,
      });
    });

    // POST /pause - Interrupt the run in flight
    this.app.post("/pause", (req, res) => {
      this.pauseCount++;
      if (!this.isProcessing) {
        return res.json({
          success: false,
          message: "No active processing to pause",
        });
      }
      this.stopProcessing();
      this.broadcast("turn.interrupted", {
        type: "turn.interrupted",
        reason: "user",
        notice: "Paused",
      });
      res.json({ success: true, message: "Agent run paused" });
    });

    // POST /permission - Answer a pending permission request
    this.app.post("/permission", (req, res) => {
      const { requestId, approved } = req.body;
      if (!this.pendingPermission) {
        return res.status(400).json({ error: "No pending permission request" });
      }
      if (this.pendingPermission.requestId !== requestId) {
        return res.status(400).json({ error: "Invalid request ID" });
      }
      this.pendingPermission = null;
      this.permissionResponses.push({ requestId, approved: Boolean(approved) });
      this.broadcast("permission.resolved", {
        type: "permission.resolved",
        requestId,
        approved: Boolean(approved),
      });
      res.json({ success: true, approved: Boolean(approved) });
    });

    // POST /exit - Shutdown server
    this.app.post("/exit", (req, res) => {
      res.json({
        message: "Server shutting down",
        success: true,
      });

      void this.stop();
    });
  }

  private snapshot() {
    return {
      session: {
        sessionId: "mock-session",
        history: this.messages.map((msg) => ({
          message: msg,
          contextItems: [],
        })),
        workspaceDirectory: "/mock/workspace",
      },
      isProcessing: this.isProcessing,
      messageQueueLength: 0,
      pendingPermission: this.pendingPermission,
    };
  }

  private broadcast(type: string, event: Record<string, unknown>) {
    const payload = JSON.stringify({
      sessionId: "mock-session",
      turnId: "mock-turn",
      seq: 0,
      timestamp: Date.now(),
      ...event,
    });
    const chunk = `event: ${type}\ndata: ${payload}\n\n`;
    for (const res of this.eventConnections) {
      try {
        res.write(chunk);
      } catch {
        this.eventConnections.delete(res);
      }
    }
  }

  private processResponse() {
    if (this.isProcessing) return;

    this.isProcessing = true;

    // Get the response to simulate
    const response =
      this.responses[this.currentResponseIndex % this.responses.length];
    this.currentResponseIndex++;

    // Simulate streaming response
    let currentContent = "";
    let charIndex = 0;

    // Add initial streaming message
    const streamingMessage: ChatCompletionMessageParam = {
      role: "assistant",
      content: "",
    };
    this.messages.push(streamingMessage);

    // Simulate character-by-character streaming (but faster for tests)
    this.streamInterval = setInterval(() => {
      if (charIndex < response.length) {
        currentContent += response[charIndex];
        streamingMessage.content = currentContent;
        charIndex++;
        this.broadcast("content.delta", {
          type: "content.delta",
          delta: response[charIndex - 1],
        });
      } else {
        // Finish streaming
        this.isProcessing = false;

        if (this.streamInterval) {
          clearInterval(this.streamInterval);
          this.streamInterval = null;
        }
        this.broadcast("turn.completed", {
          type: "turn.completed",
          content: currentContent,
        });
      }
    }, this.streamDelayMs);
  }

  private stopProcessing() {
    this.isProcessing = false;
    if (this.streamInterval) {
      clearInterval(this.streamInterval);
      this.streamInterval = null;
    }
  }

  /** Queue a tool permission request, as the served engine would. */
  public requestPermission(permission: MockPendingPermission): void {
    this.pendingPermission = permission;
    this.broadcast("permission.requested", {
      type: "permission.requested",
      requestId: permission.requestId,
      toolName: permission.toolName,
      toolArgs: permission.toolArgs,
    });
  }

  /** Drop every open SSE stream without stopping the HTTP server. */
  public disconnectClients(): void {
    for (const res of this.eventConnections) {
      try {
        res.end();
      } catch {
        // already closed
      }
    }
    this.eventConnections.clear();
  }

  public getMessages(): ChatCompletionMessageParam[] {
    return [...this.messages];
  }

  public clearMessages(): void {
    this.messages = [];
  }

  public setResponses(responses: string[]): void {
    this.responses = responses;
    this.currentResponseIndex = 0;
  }

  public getStateRequestCount(): number {
    return this.stateRequestCount;
  }

  public getOpenEventConnections(): number {
    return this.eventConnections.size;
  }

  public getPauseCount(): number {
    return this.pauseCount;
  }

  public getPermissionResponses(): MockPermissionResponse[] {
    return [...this.permissionResponses];
  }

  public getPendingPermission(): MockPendingPermission | null {
    return this.pendingPermission;
  }

  public isServerProcessing(): boolean {
    return this.isProcessing;
  }

  public async start(port: number = 0): Promise<number> {
    return new Promise((resolve, reject) => {
      this.server = this.app.listen(port, "127.0.0.1", (err?: Error) => {
        if (err) {
          reject(err);
        } else {
          const actualPort = (this.server!.address() as any)?.port || port;
          resolve(actualPort);
        }
      });
    });
  }

  public async stop(): Promise<void> {
    this.stopProcessing();
    this.disconnectClients();
    return new Promise((resolve) => {
      if (this.server) {
        this.server.close(() => {
          this.server = null;
          resolve();
        });
      } else {
        resolve();
      }
    });
  }
}
