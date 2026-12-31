import type {
  AgentInfo,
  AppState,
  CompletionStatus,
  ConfigOption,
  ContextAttachment,
  HostMessage,
  MessagePart,
  PairedDevice,
  Settings,
  SlashCommand,
  ThreadState,
  UiMessage,
  WebviewMessage,
} from "@shared/protocol"
import { REGISTRY_AGENTS } from "@/data/registry.generated"
import type { Bridge } from "@/bridge"

const DEMO_CONFIG: ConfigOption[] = [
  {
    id: "mode",
    name: "Mode",
    description: "Session mode",
    category: "mode",
    type: "select",
    currentValue: "code",
    options: [
      { value: "code", name: "Code", description: "Read and edit files in the workspace" },
      { value: "plan", name: "Plan", description: "Analyze and plan without editing" },
    ],
  },
  {
    id: "model",
    name: "Model",
    description: "Model for this thread",
    category: "model",
    type: "select",
    currentValue: "magpie/one",
    options: [
      { value: "magpie/one", name: "magpie/one · routing group", description: "Automatic routing across providers" },
      { value: "claude-sonnet-4-5", name: "Claude Sonnet 4.5", description: "Anthropic" },
      { value: "gpt-5-codex", name: "GPT-5 Codex", description: "OpenAI" },
    ],
  },
  {
    id: "thought_level",
    name: "Thinking",
    description: "How much time to spend reasoning",
    category: "thought_level",
    type: "select",
    currentValue: "high",
    options: [
      { value: "low", name: "Low" },
      { value: "medium", name: "Medium" },
      { value: "high", name: "High" },
    ],
  },
]

const DEMO_COMMANDS: SlashCommand[] = [
  { name: "compact", description: "Compact the conversation history", inputHint: "[notes]" },
  { name: "review", description: "Review current workspace changes" },
  { name: "init", description: "Create an AGENTS.md for this project" },
  { name: "model", description: "Switch the active model" },
]

const MOCK_FILES = [
  "src/acp/client.ts",
  "src/acp/controller.ts",
  "src/acp/config.ts",
  "src/acp/registry.ts",
  "src/extension.ts",
  "src/completion.ts",
  "src/selectionHint.ts",
  "webview/src/App.tsx",
  "webview/src/components/Chat.tsx",
  "webview/src/components/Composer.tsx",
  "webview/src/components/Settings.tsx",
  "webview/src/components/Markdown.tsx",
  "shared/protocol.ts",
  "package.json",
  "README.md",
  "docs/protocol-ahp.md",
]

const DEMO_REPLY = `I added a backoff wrapper around the ACP handshake and made cleanup unconditional.

### Changes
- \`initialize()\` now retries transient spawn/IPC failures up to **4 times** with exponential backoff (\`250ms → 2s\`).
- The spawned process is always disposed when \`initialize\` or \`session/new\` fails, so no orphan agents remain.
- Cancellation during startup aborts the retry loop immediately.

\`\`\`ts
async function withBackoff<T>(task: () => Promise<T>, attempts = 4): Promise<T> {
  let lastError: unknown
  for (let attempt = 0; attempt < attempts; attempt++) {
    try {
      return await task()
    } catch (error) {
      lastError = error
      await delay(250 * 2 ** attempt)
    }
  }
  throw lastError
}
\`\`\`

The next logical step is a unit test for the retry timing using a fake agent process.`

function registryAgent(id: string): AgentInfo | undefined {
  const entry = REGISTRY_AGENTS.find((agent) => agent.id === id)
  if (!entry) return undefined
  return {
    id: entry.id,
    name: entry.name,
    description: entry.description,
    source: "registry",
    command: "npx",
    args: ["-y", entry.id],
  }
}

const DEMO_TITLE = "Add retry with backoff to ACP client"

function demoMessages(): UiMessage[] {
  const user: UiMessage = {
    id: "demo-user-1",
    role: "user",
    createdAt: Date.now() - 42000,
    contexts: [
      {
        id: "ctx-demo",
        kind: "selection",
        path: "src/acp/client.ts",
        name: "client.ts",
        startLine: 109,
        endLine: 134,
      },
    ],
    parts: [
      {
        type: "text",
        text: "The ACP handshake can fail when the agent process is slow to boot. Add retry with backoff to initialize and make sure the process is cleaned up if it still fails.",
      },
    ],
  }
  const assistant: UiMessage = {
    id: "demo-assistant-1",
    role: "assistant",
    createdAt: Date.now() - 38000,
    durationMs: 6400,
    agentId: "opencode",
    parts: [
      {
        type: "reasoning",
        state: "done",
        startedAt: Date.now() - 38000,
        durationMs: 4200,
        text: "The initialize call is awaited once in startSession and any rejection disposes the client. I need a backoff helper around the request, keep cancellation responsive, and verify the child process is killed when retries are exhausted.",
      },
      {
        type: "tool",
        toolCallId: "tool-demo-1",
        title: "Read src/acp/client.ts",
        kind: "read",
        status: "completed",
        locations: [{ path: "src/acp/client.ts", line: 118 }],
        content: [
          {
            type: "text",
            text: "  start(): Promise<void> {\n    if (this.started) return Promise.resolve()\n    this.started = true\n    this.spawnPromise = new Promise<void>((resolve, reject) => {",
          },
        ],
      },
      {
        type: "tool",
        toolCallId: "tool-demo-2",
        title: "Edit src/acp/client.ts",
        kind: "edit",
        status: "completed",
        locations: [{ path: "src/acp/client.ts", line: 180 }],
        content: [
          {
            type: "diff",
            path: "src/acp/client.ts",
            oldText: "initialize(params: Record<string, unknown>) {\n  return this.request(\"initialize\", params)\n}",
            newText:
              "async initialize(params: Record<string, unknown>) {\n  try {\n    return await withBackoff(() => this.request(\"initialize\", params))\n  } catch (error) {\n    this.dispose()\n    throw error\n  }\n}",
          },
        ],
      },
      {
        type: "tool",
        toolCallId: "tool-demo-3",
        title: "Run tests",
        kind: "execute",
        status: "failed",
        content: [{ type: "text", text: "npm test — 1 failing: acp.test.ts retries handshake (timeout)" }],
      },
      { type: "text", text: DEMO_REPLY },
    ],
  }
  return [user, assistant]
}

export function createMockBridge(): Bridge {
  const listeners = new Set<(message: HostMessage) => void>()
  const params = new URLSearchParams(typeof location !== "undefined" ? location.search : "")
  const enabled = ["opencode", "claude-acp", "pi-acp"]
  const customAgent: AgentInfo = {
    id: "my-agent",
    name: "My Agent",
    description: "Custom ACP agent from acp.json",
    source: "custom",
    command: "my-agent",
    args: ["--acp"],
  }
  let settings: Settings = {
    defaultAgentId: "opencode",
    enabledAgentIds: enabled,
    servers: [
      {
        id: "tnt-cloud",
        name: "TNT Cloud",
        url: "https://tnt.linanwanttodo.dpdns.org:8443",
        isDefault: true,
      },
    ],
    activeServerId: "tnt-cloud",
    theme: "auto",
    language: "auto",
    completion: {
      enabled: true,
      provider: "copilot",
      baseUrl: "https://api.openai.com/v1",
      model: "",
      hasApiKey: false,
    },
  }
  const openSettingsOnReady = params.get("settings") === "1"
  let pairedDevices: PairedDevice[] = []
  let pairingPolls = 0
  let completionStatus: CompletionStatus = {
    state: "unavailable",
    detail: "Browser preview: Copilot models are resolved by vscode.lm inside VS Code after signing in with GitHub.",
  }

  function agents(): AgentInfo[] {
    const registry = settings.enabledAgentIds.map(registryAgent).filter((agent): agent is AgentInfo => Boolean(agent))
    return [...registry, customAgent]
  }

  let thread: ThreadState = {
    id: "demo-thread",
    title: DEMO_TITLE,
    agentId: "opencode",
    status: "idle",
    messages: params.get("empty") ? [] : demoMessages(),
    configOptions: DEMO_CONFIG,
    commands: DEMO_COMMANDS,
    usage: { used: 21000, size: 512000 },
    updatedAt: Date.now(),
  }

  const emit = (message: HostMessage) => listeners.forEach((listener) => listener(message))
  function resolvedTheme(): "light" | "dark" {
    if (settings.theme === "light" || settings.theme === "dark") return settings.theme
    return params.get("theme") === "light" ? "light" : "dark"
  }
  function appState(): AppState {
    return {
      agents: agents(),
      registry: [],
      settings,
      workspace: {
        name: "tnt-go",
        root: "/home/lin/All_projects/GithubProjects/tnt-go",
      },
      acpConfigPath: "/home/lin/All_projects/GithubProjects/tnt-go/acp.json",
      acpConfigExists: true,
      resolvedTheme: resolvedTheme(),
      resolvedLocale: settings.language === "zh" ? "zh" : "en",
      threads: [{ id: thread.id, title: thread.title, agentId: thread.agentId, updatedAt: thread.updatedAt, archived: Boolean(thread.archived) }],
      completionStatus,
      version: "0.0.1",
    }
  }
  function emitThread() {
    emit({ type: "thread", thread: { ...thread, messages: thread.messages.map((message) => ({ ...message, parts: [...message.parts] })) } })
  }

  let timer: ReturnType<typeof setInterval> | undefined
  let streamCleanup: (() => void) | undefined
  let seq = 0

  function updateCompletionStatus() {
    const completion = settings.completion
    const provider = completion.provider
    if (!completion.enabled || provider === "off") {
      completionStatus = { state: "off", detail: "Tab completion is turned off." }
    } else if (provider === "copilot") {
      completionStatus = {
        state: "unavailable",
        detail: "Browser preview: Copilot models are resolved by vscode.lm inside VS Code after signing in with GitHub.",
      }
    } else if (!completion.baseUrl.trim() || !completion.model.trim()) {
      completionStatus = { state: "error", detail: "Set a base URL and model name for the custom endpoint." }
    } else if (!completion.hasApiKey) {
      completionStatus = { state: "error", detail: "Add an API key to call the custom endpoint." }
    } else {
      completionStatus = {
        state: "ready",
        detail: `Custom model ${completion.model} at ${completion.baseUrl} (browser preview — requests are only sent in VS Code).`,
      }
    }
  }

  function streamReply() {
    const assistantId = `mock-assistant-${++seq}`
    const userText = [...thread.messages].reverse().find((message) => message.role === "user")
    const promptText =
      userText?.parts
        .filter((part): part is Extract<MessagePart, { type: "text" }> => part.type === "text")
        .map((part) => part.text)
        .join(" ") ?? ""
    const assistant: UiMessage = {
      id: assistantId,
      role: "assistant",
      createdAt: Date.now(),
      agentId: thread.agentId,
      parts: [],
    }
    thread = { ...thread, status: "running", messages: [...thread.messages, assistant] }
    emitThread()

    const reasoning: Extract<MessagePart, { type: "reasoning" }> = {
      type: "reasoning",
      text: "",
      state: "streaming",
      startedAt: Date.now(),
    }
    const readTool: MessagePart = {
      type: "tool",
      toolCallId: `read-${seq}`,
      title: "Read src/acp/client.ts",
      kind: "read",
      status: "pending",
      content: [],
    }
    const textPart: Extract<MessagePart, { type: "text" }> = { type: "text", text: "" }

    const reasoningChunks = [
      "Checking the current handshake flow in src/acp/client.ts. ",
      "The initialize request has no retry and failures bubble up without killing the child process. ",
      "I'll wrap the initialize request with exponential backoff and dispose the process on final failure.",
    ]
    // Stream a shorter answer in mock so tests and previews finish quickly.
    const shortReply =
      promptText.trim().length > 0
        ? `Got it — working on **${promptText.trim().slice(0, 64)}${promptText.trim().length > 64 ? "…" : ""}**.\n\n` +
          DEMO_REPLY.slice(DEMO_REPLY.indexOf("### Changes"))
        : DEMO_REPLY

    const steps: (() => boolean)[] = []
    let i = 0
    steps.push(() => {
      const chunk = reasoningChunks[i++]
      if (chunk === undefined) return false
      reasoning.text += chunk
      if (!thread.messages.at(-1)?.parts.includes(reasoning)) thread.messages.at(-1)?.parts.push(reasoning)
      return true
    })
    let extraReasoningTicks = 4
    steps.push(() => {
      if (extraReasoningTicks-- > 0) return true
      reasoning.state = "done"
      reasoning.durationMs = Date.now() - reasoning.startedAt
      thread.messages.at(-1)?.parts.push(readTool)
      return false
    })
    let toolTicks = 0
    steps.push(() => {
      const tool = readTool as Extract<MessagePart, { type: "tool" }>
      if (toolTicks === 0) tool.status = "in_progress"
      if (toolTicks === 1) {
        tool.content = [{ type: "text", text: "start(): Promise<void> {\n  if (this.started) return Promise.resolve()" }]
        tool.locations = [{ path: "src/acp/client.ts", line: 118 }]
      }
      if (toolTicks === 2) {
        tool.status = "completed"
        thread.messages.at(-1)?.parts.push(textPart)
        return false
      }
      toolTicks++
      return true
    })
    let replyIndex = 0
    const replyChunks = shortReply.match(/[\s\S]{1,18}/g) ?? [shortReply]
    steps.push(() => {
      const chunk = replyChunks[replyIndex++]
      if (chunk === undefined) {
        textPart.text = shortReply
        thread.messages.at(-1)?.parts.push({ ...textPart })
        return false
      }
      textPart.text += chunk
      const parts = thread.messages.at(-1)?.parts
      if (parts && !parts.includes(textPart)) parts.push(textPart)
      if (replyIndex % 6 === 0) {
        thread.usage = { used: Math.min((thread.usage?.used ?? 21000) + 420, thread.usage?.size ?? 512000), size: thread.usage?.size ?? 512000 }
      }
      return true
    })
    let stepIndex = 0
    let ticks = 0
    timer = setInterval(() => {
      const step = steps[stepIndex]
      if (!step) {
        finish()
        return
      }
      const advance = step()
      ticks++
      if (!advance) stepIndex++
      if (ticks > 600) finish()
      emitThread()
    }, 45)

    streamCleanup = () => {
      if (timer) clearInterval(timer)
      timer = undefined
      const parts = thread.messages.at(-1)?.parts
      for (const part of parts ?? []) {
        if (part.type === "reasoning" && part.state === "streaming") {
          part.state = "done"
          part.durationMs = Date.now() - part.startedAt
        }
        if (part.type === "tool" && (part.status === "pending" || part.status === "in_progress")) part.status = "completed"
      }
    }

    function finish() {
      streamCleanup?.()
      streamCleanup = undefined
      const message = thread.messages.at(-1)
      if (message) message.durationMs = Math.max(800, Date.now() - message.createdAt)
      thread = { ...thread, status: "idle" }
      emitThread()
    }
  }

  function handle(message: WebviewMessage) {
    switch (message.type) {
      case "ready":
        emit({ type: "state", state: appState() })
        emitThread()
        if (openSettingsOnReady) emit({ type: "open-settings" })
        break
      case "chat/send": {
        if (timer) return
        const contexts: ContextAttachment[] = message.contexts ?? []
        const user: UiMessage = {
          id: `mock-user-${++seq}`,
          role: "user",
          createdAt: Date.now(),
          contexts,
          parts: [{ type: "text", text: message.text }],
        }
        if (thread.messages.length === 0) thread = { ...thread, title: message.text.slice(0, 60) }
        thread = { ...thread, error: undefined, messages: [...thread.messages, user] }
        emitThread()
        streamReply()
        break
      }
      case "chat/cancel": {
        if (streamCleanup) {
          streamCleanup()
          streamCleanup = undefined
          const last = thread.messages.at(-1)
          if (last && last.role === "assistant") last.durationMs = Date.now() - last.createdAt
          thread = { ...thread, status: "idle" }
          emitThread()
        }
        break
      }
      case "chat/new":
        if (streamCleanup) streamCleanup()
        if (timer) clearInterval(timer)
        timer = undefined
        streamCleanup = undefined
        thread = {
          id: `demo-thread-${++seq}`,
          title: "New Agent Thread",
          agentId: message.agentId ?? settings.defaultAgentId,
          status: "idle",
          messages: [],
          configOptions: DEMO_CONFIG.map((option) => ({ ...option })),
          commands: DEMO_COMMANDS,
          usage: { used: 0, size: 512000 },
          updatedAt: Date.now(),
        }
        emitThread()
        break
      case "config/set": {
        thread = {
          ...thread,
          configOptions: thread.configOptions.map((option) =>
            option.id === message.configId ? { ...option, currentValue: message.value } : option,
          ),
        }
        emitThread()
        break
      }
      case "files/search": {
        const q = message.query.trim().toLowerCase()
        emit({ type: "files", query: message.query, files: q ? MOCK_FILES.filter((path) => path.toLowerCase().includes(q)) : MOCK_FILES })
        break
      }
      case "pairing/create": {
        pairingPolls = 0
        emit({
          type: "pairing/code",
          pairing: {
            code: "MOCK42",
            expiresAt: new Date(Date.now() + 300_000).toISOString(),
            expiresInSeconds: 300,
            relayUrl: "wss://relay.example/ws",
            qrPayload: "tnt://pair?code=MOCK42&host=relay.example",
          },
        })
        break
      }
      case "pairing/status": {
        pairingPolls += 1
        if (pairingPolls < 3) {
          emit({ type: "pairing/status", status: { code: message.code, status: "pending", expiresInSeconds: 300 } })
          break
        }
        const device: PairedDevice = {
          id: "dev-demo",
          displayName: "Pixel 9",
          platform: "android",
          pairedAt: Math.floor(Date.now() / 1000),
          lastSeen: Math.floor(Date.now() / 1000),
        }
        if (!pairedDevices.some((item) => item.id === device.id)) pairedDevices = [device, ...pairedDevices]
        emit({
          type: "pairing/status",
          status: { code: message.code, status: "paired", expiresInSeconds: 0, deviceId: device.id, device },
        })
        break
      }
      case "pairing/devices":
        emit({ type: "pairing/devices", devices: pairedDevices })
        break
      case "pairing/remove":
        pairedDevices = pairedDevices.filter((item) => item.id !== message.deviceId)
        emit({ type: "pairing/devices", devices: pairedDevices })
        break
      case "settings/update": {
        const patch = message.patch
        const next = { ...settings, ...patch }
        if (patch.servers) next.servers = patch.servers
        settings = next
        emit({ type: "state", state: appState() })
        emit({ type: "theme", resolvedTheme: resolvedTheme() })
        break
      }
      case "completion/update": {
        const { apiKey, ...rest } = message.patch
        settings = {
          ...settings,
          completion: { ...settings.completion, ...rest, hasApiKey: Boolean(apiKey) || settings.completion.hasApiKey },
        }
        updateCompletionStatus()
        emit({ type: "state", state: appState() })
        break
      }
      case "agents/enable": {
        const ids = new Set(settings.enabledAgentIds)
        if (message.enabled) ids.add(message.agentId)
        else ids.delete(message.agentId)
        settings = { ...settings, enabledAgentIds: [...ids] }
        emit({ type: "state", state: appState() })
        break
      }
      case "agents/openAcpConfig":
      case "ui/toast":
        console.info("[mock]", message.type)
        break
      case "agents/refresh":
        emit({ type: "state", state: appState() })
        break
      case "permission/respond":
        thread = { ...thread, permission: undefined }
        emitThread()
        break
      case "thread/retry":
        break
    }
  }

  return {
    post(message) {
      handle(message)
    },
    onMessage(listener) {
      listeners.add(listener)
      return () => listeners.delete(listener)
    },
  }
}
