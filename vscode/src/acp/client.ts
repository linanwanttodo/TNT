import { spawn, type ChildProcessWithoutNullStreams } from "node:child_process"
import { mkdir, readFile, writeFile } from "node:fs/promises"
import { dirname } from "node:path"

export class AcpError extends Error {
  code: number
  data?: unknown

  constructor(code: number, message: string, data?: unknown) {
    super(message)
    this.name = "AcpError"
    this.code = code
    this.data = data
  }
}

export interface PermissionOption {
  optionId: string
  name: string
  kind: "allow_once" | "allow_always" | "reject_once" | "reject_always"
}

export interface RequestPermissionParams {
  sessionId: string
  toolCall?: {
    toolCallId?: string
    title?: string
    kind?: string
    status?: string
  }
  options: PermissionOption[]
}

export type PermissionOutcome =
  | { outcome: "selected"; optionId: string }
  | { outcome: "cancelled" }

export interface RequestPermissionResponse {
  outcome: PermissionOutcome
}

export interface AcpHandlers {
  onSessionUpdate?: (params: Record<string, unknown>) => void
  onPermission?: (params: RequestPermissionParams) => Promise<RequestPermissionResponse>
  onStderr?: (line: string) => void
  onExit?: (info: { code: number | null; signal: NodeJS.Signals | null; error?: Error; requested: boolean }) => void
}

interface PendingRequest {
  method: string
  resolve: (value: unknown) => void
  reject: (error: Error) => void
}

interface JsonRpcMessage {
  jsonrpc?: string
  id?: string | number | null
  method?: string
  params?: Record<string, unknown>
  result?: unknown
  error?: { code?: number; message?: string; data?: unknown }
}

export interface AcpClientOptions {
  cwd: string
  env?: Record<string, string>
  handlers?: AcpHandlers
}

export class AcpClient {
  private child: ChildProcessWithoutNullStreams | undefined
  private nextId = 1
  private pending = new Map<number, PendingRequest>()
  private buffer = ""
  private stderrBuffer = ""
  private stderrLines: string[] = []
  private started = false
  private closed = false
  private requestedExit = false
  private killTimer: NodeJS.Timeout | undefined
  private exitInfo: { code: number | null; signal: NodeJS.Signals | null } | undefined

  constructor(
    private readonly command: string,
    private readonly args: string[],
    private readonly options: AcpClientOptions,
  ) {}

  get isRunning(): boolean {
    return Boolean(this.child) && !this.closed
  }

  get stderrTail(): string {
    return this.stderrLines.slice(-12).join("\n")
  }

  get exitDescription(): string {
    if (this.exitInfo?.signal) return `signal ${this.exitInfo.signal}`
    if (this.exitInfo?.code !== undefined && this.exitInfo?.code !== null) return `code ${this.exitInfo.code}`
    return "unknown status"
  }

  start(): Promise<void> {
    if (this.started) return Promise.resolve(this.spawnPromise ?? Promise.resolve())
    this.started = true
    this.spawnPromise = new Promise<void>((resolve, reject) => {
      let settled = false
      const fail = (error: Error) => {
        if (settled) return
        settled = true
        reject(error)
      }
      let child: ChildProcessWithoutNullStreams
      try {
        child = spawn(this.command, this.args, {
          cwd: this.options.cwd,
          env: { ...process.env, ...this.options.env },
          stdio: ["pipe", "pipe", "pipe"],
          windowsHide: true,
        })
      } catch (error) {
        fail(error as Error)
        return
      }
      this.child = child

      child.once("spawn", () => {
        if (settled) return
        settled = true
        resolve()
      })

      child.once("error", (error) => {
        this.closed = true
        fail(error)
        this.rejectAll(new Error(`Failed to start ${this.command}: ${error.message}`))
        if (!this.requestedExit) {
          this.options.handlers?.onExit?.({ code: null, signal: null, error, requested: false })
        }
      })

      child.stdout.setEncoding("utf8")
      child.stdout.on("data", (chunk: string) => {
        this.buffer += chunk
        let newline = this.buffer.indexOf("\n")
        while (newline !== -1) {
          const line = this.buffer.slice(0, newline).replace(/\r$/, "")
          this.buffer = this.buffer.slice(newline + 1)
          if (line.trim()) this.handleLine(line)
          newline = this.buffer.indexOf("\n")
        }
      })

      child.stderr.setEncoding("utf8")
      child.stderr.on("data", (chunk: string) => {
        this.stderrBuffer += chunk
        let newline = this.stderrBuffer.indexOf("\n")
        while (newline !== -1) {
          const line = this.stderrBuffer.slice(0, newline).replace(/\r$/, "")
          this.stderrBuffer = this.stderrBuffer.slice(newline + 1)
          this.recordStderr(line)
          newline = this.stderrBuffer.indexOf("\n")
        }
      })

      child.once("exit", (code, signal) => {
        if (this.stderrBuffer.trim()) {
          this.recordStderr(this.stderrBuffer.trim())
          this.stderrBuffer = ""
        }
        this.closed = true
        this.exitInfo = { code, signal }
        if (this.killTimer) clearTimeout(this.killTimer)
        const error = new Error(
          `Agent process exited (${signal ? `signal ${signal}` : `code ${code}`})${this.stderrTail ? `: ${this.stderrTail}` : ""}`,
        )
        this.rejectAll(error)
        this.options.handlers?.onExit?.({ code, signal, requested: this.requestedExit })
      })
    })
    return this.spawnPromise
  }

  private spawnPromise: Promise<void> | undefined

  private recordStderr(line: string): void {
    this.stderrLines.push(line)
    if (this.stderrLines.length > 80) this.stderrLines.shift()
    this.options.handlers?.onStderr?.(line)
  }

  private rejectAll(error: Error): void {
    for (const pending of this.pending.values()) pending.reject(error)
    this.pending.clear()
  }

  private handleLine(line: string): void {
    let message: JsonRpcMessage
    try {
      message = JSON.parse(line) as JsonRpcMessage
    } catch {
      return
    }
    if (!message || typeof message !== "object") return

    if (typeof message.method === "string") {
      if (message.id !== undefined && message.id !== null) {
        void this.handleAgentRequest(message.id, message.method, message.params ?? {})
      } else if (message.method === "session/update") {
        this.options.handlers?.onSessionUpdate?.(message.params ?? {})
      }
      return
    }

    if (typeof message.id === "number") {
      const pending = this.pending.get(message.id)
      if (!pending) return
      this.pending.delete(message.id)
      if (message.error) {
        pending.reject(
          new AcpError(message.error.code ?? -32603, message.error.message ?? `${pending.method} failed`, message.error.data),
        )
      } else {
        pending.resolve(message.result)
      }
    }
  }

  private async handleAgentRequest(id: string | number, method: string, params: Record<string, unknown>): Promise<void> {
    try {
      switch (method) {
        case "session/request_permission": {
          const request = params as unknown as RequestPermissionParams
          let response: RequestPermissionResponse = { outcome: { outcome: "cancelled" } }
          if (this.options.handlers?.onPermission) {
            response = await this.options.handlers.onPermission({
              sessionId: request.sessionId,
              toolCall: request.toolCall,
              options: Array.isArray(request.options) ? request.options : [],
            })
          }
          this.writeMessage({ jsonrpc: "2.0", id, result: response })
          return
        }
        case "fs/read_text_file": {
          const path = String(params.path ?? "")
          if (!path) throw new Error("path is required")
          const raw = await readFile(path, "utf8")
          let content = raw
          if (typeof params.line === "number") {
            const line = Math.max(1, Math.floor(params.line))
            const lines = raw.split("\n")
            const limit = typeof params.limit === "number" ? Math.max(0, Math.floor(params.limit)) : undefined
            content = lines.slice(line - 1, limit === undefined ? undefined : line - 1 + limit).join("\n")
          }
          this.writeMessage({ jsonrpc: "2.0", id, result: { content } })
          return
        }
        case "fs/write_text_file": {
          const path = String(params.path ?? "")
          if (!path) throw new Error("path is required")
          const content = String(params.content ?? "")
          await mkdir(dirname(path), { recursive: true })
          await writeFile(path, content, "utf8")
          this.writeMessage({ jsonrpc: "2.0", id, result: null })
          return
        }
        default:
          this.writeMessage({
            jsonrpc: "2.0",
            id,
            error: { code: -32601, message: `Method not supported by this client: ${method}` },
          })
      }
    } catch (error) {
      this.writeMessage({
        jsonrpc: "2.0",
        id,
        error: { code: -32603, message: (error as Error).message ?? String(error) },
      })
    }
  }

  private writeMessage(message: Record<string, unknown>): void {
    const stdin = this.child?.stdin
    if (!stdin || stdin.destroyed || stdin.writableEnded) {
      throw new Error("Agent process is not accepting input")
    }
    stdin.write(`${JSON.stringify(message)}\n`)
  }

  request<T = unknown>(method: string, params?: Record<string, unknown>): Promise<T> {
    if (!this.child || this.closed) {
      return Promise.reject(new Error("Agent process is not running"))
    }
    const id = this.nextId++
    return new Promise<T>((resolve, reject) => {
      this.pending.set(id, { method, resolve: resolve as (value: unknown) => void, reject })
      try {
        const message: Record<string, unknown> = { jsonrpc: "2.0", id, method }
        if (params !== undefined) message.params = params
        this.writeMessage(message)
      } catch (error) {
        this.pending.delete(id)
        reject(error as Error)
      }
    })
  }

  notify(method: string, params?: Record<string, unknown>): void {
    if (!this.child || this.closed) return
    const message: Record<string, unknown> = { jsonrpc: "2.0", method }
    if (params !== undefined) message.params = params
    try {
      this.writeMessage(message)
    } catch {
      // The exit handler reports the failure.
    }
  }

  initialize(params: Record<string, unknown>): Promise<Record<string, unknown>> {
    return this.request("initialize", params)
  }

  newSession(params: Record<string, unknown>): Promise<Record<string, unknown>> {
    return this.request("session/new", params)
  }

  prompt(sessionId: string, prompt: unknown[]): Promise<{ stopReason?: string }> {
    return this.request("session/prompt", { sessionId, prompt })
  }

  cancel(sessionId: string): void {
    this.notify("session/cancel", { sessionId })
  }

  setConfigOption(sessionId: string, configId: string, value: string | boolean): Promise<Record<string, unknown>> {
    return this.request("session/set_config_option", { sessionId, configId, value })
  }

  setMode(sessionId: string, modeId: string): Promise<Record<string, unknown>> {
    return this.request("session/set_mode", { sessionId, modeId })
  }

  dispose(): void {
    this.requestedExit = true
    const child = this.child
    if (!child || this.closed) {
      this.closed = true
      return
    }
    this.closed = true
    this.rejectAll(new Error("Agent session closed"))
    try {
      child.stdin.end()
    } catch {
      // ignore
    }
    try {
      child.kill("SIGTERM")
    } catch {
      // ignore
    }
    this.killTimer = setTimeout(() => {
      if (child.exitCode === null && child.signalCode === null) {
        try {
          child.kill("SIGKILL")
        } catch {
          // ignore
        }
      }
    }, 1500)
    this.killTimer.unref?.()
  }
}
