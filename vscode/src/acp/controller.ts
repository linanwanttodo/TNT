import * as vscode from "vscode"
import { randomUUID } from "node:crypto"
import { existsSync, readFileSync } from "node:fs"
import { homedir } from "node:os"
import { basename, isAbsolute, join, relative, resolve } from "node:path"
import { pathToFileURL } from "node:url"
import {
  AcpClient,
  type PermissionOutcome,
  type RequestPermissionParams,
  type RequestPermissionResponse,
} from "./client"
import { acpConfigPath, ensureAcpConfigFile, readAcpConfig } from "./config"
import { ensureBinaryAgentInstalled, isCommandOnPath } from "./install"
import {
  DEFAULT_AGENT_ID,
  DEFAULT_ENABLED_AGENTS,
  allRegistryAgentsInfo,
  registryEntry,
  resolveRegistryAgent,
} from "./registry"
import { COMPLETION_SECRET_KEY, CompletionManager } from "../completion"
import {
  createPairingCode,
  getPairingStatus,
  listPairedDevices,
  removePairedDevice,
} from "../pairing"
import { resolveLocale, translate, type HostKey } from "../i18n"
import type {
  AgentInfo,
  AppState,
  CompletionSettings,
  ConfigOption,
  ConfigOptionChoice,
  ContextAttachment,
  ContextUsage,
  HostMessage,
  Locale,
  MessagePart,
  PendingPermission,
  PermissionOption,
  PlanEntry,
  ReasoningPart,
  ServerConfig,
  Settings,
  SlashCommand,
  ThreadState,
  ThreadSummary,
  ToolContent,
  ToolKind,
  ToolPart,
  ToolStatus,
  UiMessage,
  WebviewMessage,
  WorkspaceInfo,
} from "../../shared/protocol"

export const DEFAULT_SERVER_URL = "https://tnt.linanwanttodo.dpdns.org:8443"
const DEFAULT_SERVER_ID = "tnt-cloud"
const DEFAULT_SERVER: ServerConfig = {
  id: DEFAULT_SERVER_ID,
  name: "TNT Cloud",
  url: DEFAULT_SERVER_URL,
  isDefault: true,
}
const DEFAULT_SETTINGS: Settings = {
  defaultAgentId: DEFAULT_AGENT_ID,
  enabledAgentIds: [...DEFAULT_ENABLED_AGENTS],
  servers: [DEFAULT_SERVER],
  activeServerId: DEFAULT_SERVER_ID,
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

const TOOL_KINDS: ToolKind[] = ["read", "edit", "delete", "move", "search", "execute", "think", "fetch", "switch_mode", "other"]
const TOOL_STATUSES: ToolStatus[] = ["pending", "in_progress", "completed", "failed"]

function normalizeToolKind(value: unknown): ToolKind {
  return typeof value === "string" && (TOOL_KINDS as string[]).includes(value) ? (value as ToolKind) : "other"
}

function normalizeToolStatus(value: unknown, fallback: ToolStatus = "pending"): ToolStatus {
  return typeof value === "string" && (TOOL_STATUSES as string[]).includes(value) ? (value as ToolStatus) : fallback
}

function normalizePermissionOptionKind(value: unknown): PermissionOption["kind"] {
  switch (value) {
    case "allow_once":
    case "allow_always":
    case "reject_once":
    case "reject_always":
      return value
    default:
      return "allow_once"
  }
}

function normalizeToolContent(content: unknown): ToolContent[] {
  if (!Array.isArray(content)) return []
  const result: ToolContent[] = []
  for (const item of content) {
    if (!item || typeof item !== "object") continue
    const entry = item as Record<string, unknown>
    if (entry.type === "content") {
      const inner = entry.content as Record<string, unknown> | undefined
      if (inner?.type === "text" && typeof inner.text === "string") {
        result.push({ type: "text", text: inner.text })
      }
    } else if (entry.type === "diff" && typeof entry.path === "string") {
      result.push({
        type: "diff",
        path: entry.path,
        oldText: typeof entry.oldText === "string" ? entry.oldText : undefined,
        newText: typeof entry.newText === "string" ? entry.newText : "",
      })
    } else if (entry.type === "terminal") {
      result.push({ type: "terminal", terminalId: String(entry.terminalId ?? "") })
    }
  }
  return result
}

function normalizeLocations(locations: unknown): { path: string; line?: number }[] | undefined {
  if (!Array.isArray(locations)) return undefined
  const result: { path: string; line?: number }[] = []
  for (const item of locations) {
    if (!item || typeof item !== "object") continue
    const entry = item as Record<string, unknown>
    if (typeof entry.path !== "string") continue
    result.push({ path: entry.path, line: typeof entry.line === "number" ? entry.line : undefined })
  }
  return result.length > 0 ? result : undefined
}

function flattenChoices(raw: unknown): ConfigOptionChoice[] {
  if (!Array.isArray(raw)) return []
  const choices: ConfigOptionChoice[] = []
  for (const item of raw) {
    if (!item || typeof item !== "object") continue
    const entry = item as Record<string, unknown>
    if (Array.isArray(entry.options)) {
      choices.push(...flattenChoices(entry.options))
    } else if (typeof entry.value === "string") {
      choices.push({
        value: entry.value,
        name: typeof entry.name === "string" ? entry.name : entry.value,
        description: typeof entry.description === "string" ? entry.description : undefined,
      })
    }
  }
  return choices
}

function normalizeConfigOptions(raw: unknown): ConfigOption[] {
  if (!Array.isArray(raw)) return []
  const options: ConfigOption[] = []
  for (const item of raw) {
    if (!item || typeof item !== "object") continue
    const entry = item as Record<string, unknown>
    const id = typeof entry.id === "string" ? entry.id : undefined
    const name = typeof entry.name === "string" ? entry.name : id
    if (!id || !name) continue
    const description = typeof entry.description === "string" ? entry.description : undefined
    const category = typeof entry.category === "string" ? entry.category : undefined
    if (entry.type === "boolean") {
      options.push({
        id,
        name,
        description,
        category,
        type: "boolean",
        currentValue: entry.currentValue === true,
        options: [],
      })
    } else if (entry.type === "select") {
      options.push({
        id,
        name,
        description,
        category,
        type: "select",
        currentValue: typeof entry.currentValue === "string" ? entry.currentValue : "",
        options: flattenChoices(entry.options),
      })
    }
  }
  return options
}

function modesToConfigOption(modes: unknown): ConfigOption | undefined {
  if (!modes || typeof modes !== "object") return undefined
  const state = modes as Record<string, unknown>
  if (!Array.isArray(state.availableModes)) return undefined
  const choices: ConfigOptionChoice[] = []
  for (const item of state.availableModes) {
    if (!item || typeof item !== "object") continue
    const mode = item as Record<string, unknown>
    if (typeof mode.id !== "string") continue
    choices.push({
      value: mode.id,
      name: typeof mode.name === "string" ? mode.name : mode.id,
      description: typeof mode.description === "string" ? mode.description : undefined,
    })
  }
  if (choices.length === 0) return undefined
  return {
    id: "__mode",
    name: "Mode",
    description: "Session mode",
    category: "mode",
    type: "select",
    currentValue: typeof state.currentModeId === "string" ? state.currentModeId : choices[0].value,
    options: choices,
  }
}

function normalizePlanEntries(raw: unknown): PlanEntry[] {
  if (!Array.isArray(raw)) return []
  const entries: PlanEntry[] = []
  for (const item of raw) {
    if (!item || typeof item !== "object") continue
    const entry = item as Record<string, unknown>
    if (typeof entry.content !== "string") continue
    const status =
      entry.status === "in_progress" || entry.status === "completed" || entry.status === "pending" ? entry.status : "pending"
    entries.push({
      content: entry.content,
      status,
      priority:
        entry.priority === "high" || entry.priority === "medium" || entry.priority === "low" ? entry.priority : undefined,
    })
  }
  return entries
}

function normalizeAvailableCommands(raw: unknown): SlashCommand[] {
  if (!Array.isArray(raw)) return []
  const commands: SlashCommand[] = []
  for (const item of raw) {
    if (!item || typeof item !== "object") continue
    const entry = item as Record<string, unknown>
    if (typeof entry.name !== "string") continue
    const input = entry.input as Record<string, unknown> | undefined
    commands.push({
      name: entry.name,
      description: typeof entry.description === "string" ? entry.description : "",
      inputHint: typeof input?.hint === "string" ? input.hint : undefined,
    })
  }
  return commands
}

function normalizeUsage(raw: Record<string, unknown>): ContextUsage | undefined {
  const used = typeof raw.used === "number" ? raw.used : undefined
  const size = typeof raw.size === "number" ? raw.size : undefined
  if (used === undefined || size === undefined) return undefined
  let cost: ContextUsage["cost"]
  if (raw.cost && typeof raw.cost === "object") {
    const rawCost = raw.cost as Record<string, unknown>
    if (typeof rawCost.amount === "number" && typeof rawCost.currency === "string") {
      cost = { amount: rawCost.amount, currency: rawCost.currency }
    }
  }
  return { used, size, cost }
}

function titleFromPrompt(text: string, emptyTitle: string): string {
  const firstLine = text.trim().split(/\r?\n/)[0]?.replace(/\s+/g, " ").trim() ?? ""
  if (!firstLine) return emptyTitle
  return firstLine.length > 60 ? `${firstLine.slice(0, 57)}…` : firstLine
}

function errorMessage(error: unknown, locale: Locale = "en"): string {
  if (error instanceof Error) {
    if (/ENOENT/.test(error.message)) {
      return translate(locale, "error.agentCommandNotFound", { message: error.message })
    }
    return error.message
  }
  return String(error)
}

function delay(ms: number): Promise<void> {
  return new Promise((resolveDelay) => setTimeout(resolveDelay, ms))
}

export class AgentController {
  private webview: vscode.Webview | undefined
  private webviewReady = false
  private pendingOpenSettings = false
  private settings: Settings
  private agents: AgentInfo[] = []
  private customAgents: AgentInfo[] = []
  private acpPath: string
  private agentStorageRoot: string
  private acpExists = false
  private acpError: string | undefined
  private workspace: WorkspaceInfo
  private thread!: ThreadState
  private client: AcpClient | undefined
  private startingClient: AcpClient | undefined
  private sessionId: string | undefined
  private assistantMessageId: string | undefined
  private pendingPermissions = new Map<
    string,
    { resolve: (response: RequestPermissionResponse) => void; params: RequestPermissionParams }
  >()
  private earlyUpdates = new Map<string, Record<string, unknown>[]>()
  private promptActive = false
  private promptDone: Promise<void> | undefined
  private cancelled = false
  private runId = 0
  private lastSend: { text: string; mentions: string[]; contexts: ContextAttachment[] } | undefined
  private threadSyncTimer: NodeJS.Timeout | undefined
  private persistTimer: NodeJS.Timeout | undefined
  private threads: ThreadState[] = []
  private version: string
  private completion: CompletionManager
  private pendingContexts: ContextAttachment[] = []

  constructor(
    private readonly context: vscode.ExtensionContext,
    private readonly output: vscode.OutputChannel,
  ) {
    this.settings = this.loadSettings()
    const folder = vscode.workspace.workspaceFolders?.[0]
    this.workspace = folder
      ? { name: folder.name, root: folder.uri.fsPath }
      : { name: this.t("workspace.none"), root: null }
    this.acpPath = acpConfigPath(this.workspace.root, context.globalStorageUri.fsPath)
    this.agentStorageRoot = join(context.globalStorageUri.fsPath, "agents")
    this.version = String(context.extension.packageJSON.version ?? "0.0.1")
    this.completion = new CompletionManager(
      context,
      () => this.settings.completion,
      () => {
        if (this.webviewReady) this.postState()
      },
      output,
      () => this.resolvedLocale(),
    )
    void this.completion.refreshStatus()
    this.refreshAgents(false)
    this.restoreThreads()
  }

  locale(): Locale {
    return this.resolvedLocale()
  }

  private resolvedLocale(): Locale {
    return resolveLocale(this.settings.language, vscode.env.language)
  }

  private t(key: HostKey, params?: Record<string, string | number>): string {
    return translate(this.resolvedLocale(), key, params)
  }

  private threadError(error: unknown): string {
    return errorMessage(error, this.resolvedLocale())
  }

  private loadSettings(): Settings {
    const stored = this.context.globalState.get<Partial<Settings>>("tnt.settings")
    const settings: Settings = {
      ...DEFAULT_SETTINGS,
      ...(stored ?? {}),
      servers: Array.isArray(stored?.servers) ? stored.servers : [...DEFAULT_SETTINGS.servers],
      enabledAgentIds: Array.isArray(stored?.enabledAgentIds)
        ? stored.enabledAgentIds.filter((id): id is string => typeof id === "string" && Boolean(registryEntry(id)))
        : [...DEFAULT_ENABLED_AGENTS],
      completion: {
        ...DEFAULT_SETTINGS.completion,
        ...(stored?.completion && typeof stored.completion === "object" ? stored.completion : {}),
      },
    }
    if (!settings.servers.some((server) => server.isDefault || server.id === DEFAULT_SERVER_ID)) {
      settings.servers = [DEFAULT_SERVER, ...settings.servers]
    }
    if (!settings.servers.some((server) => server.id === settings.activeServerId)) {
      settings.activeServerId = settings.servers[0]?.id ?? DEFAULT_SERVER_ID
    }
    if (settings.theme !== "auto" && settings.theme !== "light" && settings.theme !== "dark") {
      settings.theme = "auto"
    }
    if (settings.language !== "auto" && settings.language !== "en" && settings.language !== "zh") {
      settings.language = "auto"
    }
    return settings
  }

  private persistSettings(): void {
    void this.context.globalState.update("tnt.settings", this.settings)
  }

  private resolvedTheme(): "light" | "dark" {
    if (this.settings.theme === "light" || this.settings.theme === "dark") return this.settings.theme
    const kind = vscode.window.activeColorTheme.kind
    return kind === vscode.ColorThemeKind.Dark || kind === vscode.ColorThemeKind.HighContrast ? "dark" : "light"
  }

  private refreshAgents(ensureAcp = true): void {
    if (ensureAcp) {
      try {
        const folder = vscode.workspace.workspaceFolders?.[0]
        if (folder) {
          this.workspace = { name: folder.name, root: folder.uri.fsPath }
          this.acpPath = acpConfigPath(this.workspace.root, this.context.globalStorageUri.fsPath)
        }
      } catch {
        // keep previous workspace info
      }
    }
    const usedIds = new Set(allRegistryAgentsInfo().map((agent) => agent.id))
    const config = readAcpConfig(this.acpPath, this.workspace.root, usedIds, this.resolvedLocale())
    this.customAgents = config.agents
    this.acpExists = config.exists
    this.acpError = config.error
    const registryAgents = this.settings.enabledAgentIds
      .map((id) => resolveRegistryAgent(id, this.agentStorageRoot))
      .filter((agent): agent is AgentInfo => Boolean(agent))
    this.agents = [...registryAgents, ...this.customAgents]
  }

  private resolvedDefaultAgentId(): string {
    if (this.agents.some((agent) => agent.id === this.settings.defaultAgentId)) return this.settings.defaultAgentId
    return this.agents[0]?.id ?? this.settings.defaultAgentId
  }

  private createThread(agentId: string): ThreadState {
    const thread: ThreadState = {
      id: randomUUID(),
      title: this.t("thread.new"),
      agentId,
      status: "idle",
      messages: [],
      configOptions: [],
      commands: [],
      updatedAt: Date.now(),
    }
    this.threads.push(thread)
    return thread
  }

  private restoreThreads(): void {
    const stored = this.context.workspaceState.get<{ activeId?: string; threads?: ThreadState[] }>("tnt.threads")
    const restored: ThreadState[] = []
    if (stored && Array.isArray(stored.threads)) {
      for (const raw of stored.threads) {
        const thread = this.sanitizeThread(raw)
        if (thread) restored.push(thread)
      }
    }
    if (restored.length === 0) {
      this.threads = []
      this.thread = this.createThread(this.resolvedDefaultAgentId())
      return
    }
    this.threads = restored
    this.thread =
      restored.find((thread) => thread.id === stored?.activeId) ??
      restored.filter((thread) => !thread.archived).sort((a, b) => b.updatedAt - a.updatedAt)[0] ??
      restored[0]
  }

  private sanitizeThread(raw: ThreadState): ThreadState | undefined {
    if (!raw || typeof raw !== "object" || typeof raw.id !== "string" || !raw.id) return undefined
    const messages = Array.isArray(raw.messages) ? raw.messages : []
    for (const message of messages) {
      for (const part of message.parts ?? []) {
        if (part.type === "reasoning" && part.state === "streaming") {
          part.state = "done"
          part.durationMs = part.durationMs ?? 1
        } else if (part.type === "tool" && (part.status === "pending" || part.status === "in_progress")) {
          part.status = "failed"
        }
      }
    }
    return {
      id: raw.id,
      title: typeof raw.title === "string" && raw.title.trim() ? raw.title : this.t("thread.new"),
      agentId: this.resolveAgent(raw.agentId) ? raw.agentId : this.resolvedDefaultAgentId(),
      status: "idle",
      messages,
      configOptions: Array.isArray(raw.configOptions) ? raw.configOptions : [],
      commands: Array.isArray(raw.commands) ? raw.commands : [],
      usage: raw.usage,
      updatedAt: typeof raw.updatedAt === "number" ? raw.updatedAt : Date.now(),
      archived: Boolean(raw.archived),
    }
  }

  private threadSummaries(): ThreadSummary[] {
    return this.threads
      .map((thread) => ({
        id: thread.id,
        title: thread.title || this.t("thread.new"),
        agentId: thread.agentId,
        updatedAt: thread.updatedAt,
        archived: Boolean(thread.archived),
      }))
      .sort((a, b) => b.updatedAt - a.updatedAt)
  }

  private schedulePersist(): void {
    if (this.persistTimer) return
    this.persistTimer = setTimeout(() => {
      this.persistTimer = undefined
      this.persistNow()
    }, 300)
  }

  private persistNow(): void {
    const sorted = [...this.threads].sort((a, b) => b.updatedAt - a.updatedAt)
    const keep = new Set(sorted.slice(0, 60).map((thread) => thread.id))
    keep.add(this.thread.id)
    const threads = this.threads
      .filter((thread) => keep.has(thread.id))
      .map((thread) => ({ ...thread, status: "idle" as const, permission: undefined, error: undefined, sessionId: undefined }))
    void this.context.workspaceState.update("tnt.threads", { activeId: this.thread.id, threads })
  }

  attachWebview(webview: vscode.Webview | undefined): void {
    this.webview = webview
    this.webviewReady = false
  }

  private post(message: HostMessage): void {
    void this.webview?.postMessage(message)
  }

  private postState(): void {
    if (!this.webviewReady) return
    this.post({ type: "state", state: this.getState() })
  }

  private getState(): AppState {
    return {
      agents: this.agents,
      registry: allRegistryAgentsInfo(),
      settings: this.settings,
      workspace: this.workspace,
      acpConfigPath: this.acpPath,
      acpConfigExists: this.acpExists,
      acpError: this.acpError,
      resolvedTheme: this.resolvedTheme(),
      resolvedLocale: this.resolvedLocale(),
      threads: this.threadSummaries(),
      completionStatus: this.completion.status(),
      version: this.version,
    }
  }

  private scheduleThread(immediate = false): void {
    if (immediate && this.threadSyncTimer) {
      clearTimeout(this.threadSyncTimer)
      this.threadSyncTimer = undefined
    }
    if (this.threadSyncTimer) return
    if (immediate) {
      this.postThreadNow()
      return
    }
    this.threadSyncTimer = setTimeout(() => {
      this.threadSyncTimer = undefined
      this.postThreadNow()
    }, 24)
  }

  private postThreadNow(): void {
    if (!this.webviewReady) return
    this.post({ type: "thread", thread: this.thread })
    this.post({ type: "threads", threads: this.threadSummaries(), activeThreadId: this.thread.id })
    this.schedulePersist()
  }

  notifyThemeChanged(): void {
    if (!this.webviewReady) return
    const resolvedTheme = this.resolvedTheme()
    this.post({ type: "theme", resolvedTheme })
    this.postState()
  }

  requestOpenSettings(): void {
    if (this.webviewReady) {
      this.post({ type: "open-settings" })
    } else {
      this.pendingOpenSettings = true
    }
  }

  handleMessage(message: WebviewMessage): void {
    switch (message.type) {
      case "ready":
        this.webviewReady = true
        this.postState()
        this.scheduleThread(true)
        if (this.pendingOpenSettings) {
          this.pendingOpenSettings = false
          this.post({ type: "open-settings" })
        }
        for (const attachment of this.pendingContexts.splice(0)) {
          this.post({ type: "editor/selection", attachment })
        }
        break
      case "chat/send":
        void this.send(message.text, message.mentions ?? [], message.contexts ?? [])
        break
      case "chat/cancel":
        this.cancel()
        break
      case "chat/new":
        this.newThread(message.agentId)
        break
      case "thread/select":
        this.selectThread(message.threadId)
        break
      case "thread/archive":
        this.archiveThread(message.threadId, message.archived)
        break
      case "thread/setAgent":
        this.selectAgent(message.agentId)
        break
      case "config/set":
        void this.setConfigOption(message.configId, message.value)
        break
      case "permission/respond":
        this.respondPermission(message.requestId, message.optionId, Boolean(message.cancelled))
        break
      case "files/search":
        void this.searchFiles(message.query)
        break
      case "settings/update":
        void this.updateSettings(message.patch)
        break
      case "completion/update":
        void this.updateCompletion(message.patch)
        break
      case "agents/enable":
        void this.enableAgent(message.agentId, message.enabled)
        break
      case "agents/openAcpConfig":
        void this.openAcpConfig()
        break
      case "agents/refresh":
        this.refreshAgents()
        this.postState()
        this.scheduleThread(true)
        break
      case "thread/retry":
        void this.retry()
        break
      case "pairing/create":
        void this.createPairing()
        break
      case "pairing/status":
        void this.pollPairing(message.code)
        break
      case "pairing/devices":
        void this.refreshPairedDevices()
        break
      case "pairing/remove":
        void this.deletePairedDevice(message.deviceId)
        break
      case "ui/openFile":
        void this.openFile(message.path, message.line)
        break
      case "ui/openExternal":
        void this.openExternal(message.url)
        break
      case "ui/toast":
        vscode.window.setStatusBarMessage(message.message, 2500)
        break
    }
  }

  addContextAttachment(attachment: ContextAttachment): void {
    if (this.webviewReady) {
      this.post({ type: "editor/selection", attachment })
    } else {
      this.pendingContexts.push(attachment)
    }
  }

  private async updateCompletion(
    patch: Partial<Omit<CompletionSettings, "hasApiKey">> & { apiKey?: string },
  ): Promise<void> {
    const { apiKey, ...rest } = patch
    const next: CompletionSettings = { ...this.settings.completion }
    if (rest.enabled === true || rest.enabled === false) next.enabled = rest.enabled
    if (rest.provider === "off" || rest.provider === "auto" || rest.provider === "copilot" || rest.provider === "custom") {
      const changed = rest.provider !== next.provider
      next.provider = rest.provider
      if (rest.provider === "off") next.enabled = false
      else if (changed || rest.enabled === true) next.enabled = true
    }
    if (typeof rest.baseUrl === "string") next.baseUrl = rest.baseUrl.trim()
    if (typeof rest.model === "string") next.model = rest.model.trim()
    if (typeof apiKey === "string" && apiKey.trim()) {
      await this.context.secrets.store(COMPLETION_SECRET_KEY, apiKey.trim())
      next.hasApiKey = true
    }
    this.settings.completion = next
    this.persistSettings()
    await this.completion.refreshStatus()
    this.postState()
  }

  private activeServerUrl(): string | undefined {
    const server =
      this.settings.servers.find((item) => item.id === this.settings.activeServerId) ?? this.settings.servers[0]
    return server?.url
  }

  private async createPairing(): Promise<void> {
    const serverUrl = this.activeServerUrl()
    if (!serverUrl) {
      this.post({ type: "pairing/code", error: "Add a relay server first" })
      return
    }
    try {
      this.post({ type: "pairing/code", pairing: await createPairingCode(serverUrl) })
    } catch (error) {
      this.post({ type: "pairing/code", error: errorMessage(error, this.resolvedLocale()) })
    }
  }

  private async pollPairing(code: string): Promise<void> {
    const serverUrl = this.activeServerUrl()
    if (!serverUrl) return
    try {
      const status = await getPairingStatus(serverUrl, code)
      if (status.status === "paired" && status.deviceId) {
        const devices = await listPairedDevices(serverUrl)
        status.device = devices.find((device) => device.id === status.deviceId)
      }
      this.post({ type: "pairing/status", status })
    } catch (error) {
      this.post({ type: "pairing/status", error: errorMessage(error, this.resolvedLocale()) })
    }
  }

  private async refreshPairedDevices(): Promise<void> {
    const serverUrl = this.activeServerUrl()
    if (!serverUrl) return
    try {
      this.post({ type: "pairing/devices", devices: await listPairedDevices(serverUrl) })
    } catch (error) {
      this.post({ type: "pairing/devices", error: errorMessage(error, this.resolvedLocale()) })
    }
  }

  private async deletePairedDevice(deviceId: string): Promise<void> {
    const serverUrl = this.activeServerUrl()
    if (!serverUrl) return
    try {
      await removePairedDevice(serverUrl, deviceId)
      this.post({ type: "pairing/devices", devices: await listPairedDevices(serverUrl) })
    } catch (error) {
      this.post({ type: "pairing/devices", error: errorMessage(error, this.resolvedLocale()) })
    }
  }

  private detachActiveRun(): void {
    this.runId++
    this.promptActive = false
    this.promptDone = undefined
    this.cancelled = false
    this.resolveAllPermissionsCancelled()
    const client = this.client ?? this.startingClient
    this.client = undefined
    this.startingClient = undefined
    this.sessionId = undefined
    client?.dispose()
    this.closeAllStreamingReasoning()
    this.removeEmptyAssistantMessage()
    for (const message of this.thread.messages) {
      for (const part of message.parts) {
        if (part.type === "tool" && (part.status === "pending" || part.status === "in_progress")) part.status = "failed"
      }
    }
    if (this.thread.status === "running" || this.thread.status === "starting") this.thread.status = "idle"
    this.thread.permission = undefined
    this.assistantMessageId = undefined
    this.lastSend = undefined
    this.earlyUpdates.clear()
  }

  private removeEmptyThread(thread: ThreadState): void {
    if (thread.messages.length > 0) return
    const index = this.threads.indexOf(thread)
    if (index >= 0) this.threads.splice(index, 1)
  }

  newThread(agentId?: string): void {
    const previous = this.thread
    this.detachActiveRun()
    this.removeEmptyThread(previous)
    const requested = agentId && this.agents.some((agent) => agent.id === agentId) ? agentId : undefined
    const current = this.agents.some((agent) => agent.id === previous.agentId) ? previous.agentId : undefined
    this.thread = this.createThread(requested ?? current ?? this.resolvedDefaultAgentId())
    this.scheduleThread(true)
  }

  private selectThread(threadId: string): void {
    if (threadId === this.thread.id) return
    const target = this.threads.find((thread) => thread.id === threadId)
    if (!target) return
    const previous = this.thread
    this.detachActiveRun()
    this.removeEmptyThread(previous)
    if (target.archived) target.archived = false
    if (!this.resolveAgent(target.agentId)) target.agentId = this.resolvedDefaultAgentId()
    target.status = "idle"
    target.updatedAt = Date.now()
    this.thread = target
    this.scheduleThread(true)
  }

  private archiveThread(threadId: string, archived: boolean): void {
    const target = this.threads.find((thread) => thread.id === threadId)
    if (!target) return
    target.archived = archived
    if (archived && target.id === this.thread.id) {
      const previous = this.thread
      this.detachActiveRun()
      if (previous.messages.length === 0) {
        const index = this.threads.indexOf(previous)
        if (index >= 0) this.threads.splice(index, 1)
      }
      const next = this.threads
        .filter((thread) => thread.id !== previous.id && !thread.archived)
        .sort((a, b) => b.updatedAt - a.updatedAt)[0]
      this.thread = next ?? this.createThread(this.resolvedDefaultAgentId())
    }
    this.scheduleThread(true)
  }

  private selectAgent(agentId: string): void {
    if (!this.resolveAgent(agentId)) return
    if (this.thread.agentId === agentId) return
    if (this.thread.messages.length === 0 && !this.promptActive && this.thread.status === "idle") {
      this.thread.agentId = agentId
      this.thread.updatedAt = Date.now()
      this.scheduleThread(true)
      return
    }
    this.newThread(agentId)
  }

  private resolveAgent(agentId: string): AgentInfo | undefined {
    return this.agents.find((agent) => agent.id === agentId)
  }

  private appendAssistantPlaceholder(): UiMessage {
    const message: UiMessage = {
      id: randomUUID(),
      role: "assistant",
      parts: [],
      createdAt: Date.now(),
      agentId: this.thread.agentId,
    }
    this.thread.messages.push(message)
    this.assistantMessageId = message.id
    return message
  }

  private ensureAssistantMessage(): UiMessage {
    if (this.assistantMessageId) {
      const existing = this.thread.messages.find((message) => message.id === this.assistantMessageId)
      if (existing) return existing
    }
    return this.appendAssistantPlaceholder()
  }

  private removeEmptyAssistantMessage(): void {
    if (!this.assistantMessageId) return
    const message = this.thread.messages.find((entry) => entry.id === this.assistantMessageId)
    if (message && message.parts.length === 0) {
      this.thread.messages = this.thread.messages.filter((entry) => entry.id !== message.id)
    }
    this.assistantMessageId = undefined
  }

  private closeReasoning(message: UiMessage): void {
    for (const part of message.parts) {
      if (part.type === "reasoning" && part.state === "streaming") {
        part.state = "done"
        part.durationMs = Math.max(1, Date.now() - part.startedAt)
      }
    }
  }

  private closeAllStreamingReasoning(): void {
    for (const message of this.thread.messages) this.closeReasoning(message)
  }

  private resolveAllPermissionsCancelled(): void {
    for (const pending of this.pendingPermissions.values()) {
      pending.resolve({ outcome: { outcome: "cancelled" } })
    }
    this.pendingPermissions.clear()
    this.thread.permission = undefined
  }

  private async updateSettings(patch: Partial<Settings>): Promise<void> {
    const previousLocale = this.resolvedLocale()
    if (patch.servers && Array.isArray(patch.servers)) {
      const byId = new Map<string, ServerConfig>()
      for (const server of patch.servers) {
        if (!server || typeof server.id !== "string" || typeof server.url !== "string") continue
        const id = server.id.trim()
        const url = server.url.trim()
        const name = typeof server.name === "string" && server.name.trim() ? server.name.trim() : url
        if (!id || !/^https?:\/\//.test(url)) continue
        byId.set(id, { id, name, url })
      }
      const existingDefault = this.settings.servers.find((server) => server.isDefault || server.id === DEFAULT_SERVER_ID) ?? DEFAULT_SERVER
      byId.set(existingDefault.id, existingDefault)
      this.settings.servers = [...byId.values()]
    }
    if (typeof patch.activeServerId === "string" && this.settings.servers.some((server) => server.id === patch.activeServerId)) {
      this.settings.activeServerId = patch.activeServerId
    }
    if (Array.isArray(patch.enabledAgentIds)) {
      this.settings.enabledAgentIds = Array.from(
        new Set(patch.enabledAgentIds.filter((id): id is string => typeof id === "string" && Boolean(registryEntry(id)))),
      )
    }
    if (typeof patch.defaultAgentId === "string") {
      this.settings.defaultAgentId = patch.defaultAgentId
    }
    if (patch.theme === "auto" || patch.theme === "light" || patch.theme === "dark") {
      this.settings.theme = patch.theme
    }
    if (patch.language === "auto" || patch.language === "en" || patch.language === "zh") {
      this.settings.language = patch.language
    }
    this.persistSettings()
    const localeChanged = this.resolvedLocale() !== previousLocale
    if (localeChanged) {
      const oldDefault = translate(previousLocale, "thread.new")
      const newDefault = this.t("thread.new")
      for (const thread of this.threads) {
        if (thread.title === oldDefault) thread.title = newDefault
      }
      await this.completion.refreshStatus()
    }
    this.refreshAgents()
    if (!this.resolveAgent(this.settings.defaultAgentId)) {
      this.settings.defaultAgentId = this.resolvedDefaultAgentId()
    }
    if (this.thread.messages.length === 0 && this.thread.status === "idle") {
      const nextAgent =
        this.resolveAgent(this.settings.defaultAgentId) &&
        (this.settings.defaultAgentId === this.thread.agentId || !this.resolveAgent(this.thread.agentId))
          ? this.settings.defaultAgentId
          : this.resolveAgent(this.thread.agentId)
            ? this.thread.agentId
            : this.resolvedDefaultAgentId()
      if (nextAgent !== this.thread.agentId) {
        const previous = this.thread
        const index = this.threads.indexOf(previous)
        if (index >= 0) this.threads.splice(index, 1)
        this.thread = this.createThread(nextAgent)
        this.scheduleThread(true)
      }
    }
    if (localeChanged) this.scheduleThread(true)
    this.postState()
  }

  private async enableAgent(agentId: string, enabled: boolean): Promise<void> {
    if (!registryEntry(agentId)) return
    const ids = new Set(this.settings.enabledAgentIds)
    if (enabled) ids.add(agentId)
    else ids.delete(agentId)
    await this.updateSettings({ enabledAgentIds: [...ids] })
  }

  private async searchFiles(query: string): Promise<void> {
    if (!this.workspace.root) {
      this.post({ type: "files", query, files: [] })
      return
    }
    const uris = await vscode.workspace.findFiles(
      "**/*",
      "**/{node_modules,.git,dist,out,build,target,.next,vendor,.dart_tool}/**",
      800,
    )
    const paths = uris.map((uri) => vscode.workspace.asRelativePath(uri, false).replace(/\\/g, "/"))
    const q = query.trim().toLowerCase()
    const matched = q
      ? paths
          .filter((path) => path.toLowerCase().includes(q))
          .sort((a, b) => {
            const aBase = basename(a).toLowerCase()
            const bBase = basename(b).toLowerCase()
            const aScore = (aBase.startsWith(q) ? 0 : 2) + (a.toLowerCase().startsWith(q) ? 0 : 1)
            const bScore = (bBase.startsWith(q) ? 0 : 2) + (b.toLowerCase().startsWith(q) ? 0 : 1)
            return aScore - bScore || a.length - b.length || a.localeCompare(b)
          })
      : paths.slice().sort((a, b) => a.localeCompare(b))
    this.post({ type: "files", query, files: matched.slice(0, 60) })
  }

  private async openFile(path: string, line?: number): Promise<void> {
    let absolute = path
    if (!isAbsolute(path)) {
      if (!this.workspace.root) return
      absolute = resolve(this.workspace.root, path)
    }
    try {
      const document = await vscode.workspace.openTextDocument(vscode.Uri.file(absolute))
      const editor = await vscode.window.showTextDocument(document, { preview: true, viewColumn: vscode.ViewColumn.One })
      if (line && line > 0) {
        const position = new vscode.Position(Math.max(0, line - 1), 0)
        editor.selection = new vscode.Selection(position, position)
        editor.revealRange(new vscode.Range(position, position), vscode.TextEditorRevealType.InCenter)
      }
    } catch (error) {
      this.output.appendLine(`Failed to open ${absolute}: ${this.threadError(error)}`)
    }
  }

  private async openExternal(url: string): Promise<void> {
    if (!/^https?:\/\//.test(url)) return
    await vscode.env.openExternal(vscode.Uri.parse(url))
  }

  async openAcpConfig(): Promise<void> {
    try {
      ensureAcpConfigFile(this.acpPath)
      this.acpExists = true
      const document = await vscode.workspace.openTextDocument(vscode.Uri.file(this.acpPath))
      await vscode.window.showTextDocument(document, { preview: false })
    } catch (error) {
      vscode.window.showErrorMessage(this.t("error.couldNotOpenAcp", { error: this.threadError(error) }))
    }
  }

  private setStartingMessage(): void {
    this.thread.status = "starting"
    this.thread.error = undefined
    this.scheduleThread(true)
  }

  private async waitForIdlePrompt(): Promise<void> {
    if (!this.promptActive || !this.promptDone) return
    await Promise.race([this.promptDone, delay(3000)])
    if (!this.promptActive) return
    this.runId++
    const stale = this.client ?? this.startingClient
    this.client = undefined
    this.startingClient = undefined
    this.sessionId = undefined
    stale?.dispose()
    this.promptActive = false
    this.resolveAllPermissionsCancelled()
    this.closeAllStreamingReasoning()
    this.removeEmptyAssistantMessage()
    if (this.thread.status === "running" || this.thread.status === "starting") this.thread.status = "idle"
    this.scheduleThread(true)
  }

  private async startSession(agent: AgentInfo, runId: number): Promise<boolean> {
    const sessionCwd =
      this.workspace.root && existsSync(this.workspace.root) ? this.workspace.root : agent.cwd ?? homedir()
    const processCwd = agent.cwd && existsSync(agent.cwd) ? agent.cwd : sessionCwd
    let command = agent.command
    const entry = agent.source === "registry" ? registryEntry(agent.id) : undefined
    if (entry?.distribution.binary && !isCommandOnPath(command)) {
      this.output.appendLine(`[${agent.name}] installing binary agent`)
      command = await ensureBinaryAgentInstalled(entry, this.agentStorageRoot)
    }
    const client: AcpClient = new AcpClient(command, agent.args, {
      cwd: processCwd,
      env: agent.env,
      handlers: {
        onSessionUpdate: (params) => {
          if (this.client !== client) return
          const sessionId = typeof params.sessionId === "string" ? params.sessionId : ""
          if (this.sessionId && sessionId !== this.sessionId) return
          if (!this.sessionId) {
            const list = this.earlyUpdates.get(sessionId) ?? []
            list.push(params)
            this.earlyUpdates.set(sessionId, list)
            return
          }
          this.handleSessionUpdate(params)
        },
        onPermission: (params): Promise<RequestPermissionResponse> => this.handlePermissionRequest(client, params),
        onStderr: (line) => this.output.appendLine(`[${agent.name}] ${line}`),
        onExit: ({ requested }) => {
          if (requested) return
          if (this.client !== client) return
          this.output.appendLine(`[${agent.name}] exited (${client.exitDescription})`)
          this.client = undefined
          if (this.startingClient === client) this.startingClient = undefined
          this.sessionId = undefined
        },
      },
    })
    try {
      await client.start()
    } catch (error) {
      client.dispose()
      throw error
    }
    if (runId !== this.runId) {
      client.dispose()
      return false
    }
    this.client = client
    this.startingClient = client
    try {
      await client.initialize({
        protocolVersion: 1,
        clientCapabilities: {
          fs: { readTextFile: true, writeTextFile: true },
          terminal: false,
        },
        clientInfo: { name: "tnt-agent-vscode", title: "TNT Agent", version: this.version },
      })
      if (runId !== this.runId || this.client !== client) {
        this.detachClient(client)
        return false
      }
      const session = await client.newSession({ cwd: sessionCwd, mcpServers: [] })
      if (runId !== this.runId || this.client !== client) {
        this.detachClient(client)
        return false
      }
      const sessionId = typeof session.sessionId === "string" ? session.sessionId : ""
      if (!sessionId) throw new Error(this.t("error.didNotReturnSessionId"))
      this.sessionId = sessionId
      this.startingClient = undefined
      this.thread.sessionId = sessionId
      const configOptions = normalizeConfigOptions(session.configOptions)
      if (!configOptions.some((option) => option.category === "mode")) {
        const modeOption = modesToConfigOption(session.modes)
        if (modeOption) configOptions.push(modeOption)
      }
      this.thread.configOptions = configOptions
      const early = this.earlyUpdates.get(sessionId)
      this.earlyUpdates.clear()
      if (early) for (const params of early) this.handleSessionUpdate(params)
      this.output.appendLine(`[${agent.name}] session ${sessionId}`)
      this.scheduleThread(true)
      return true
    } catch (error) {
      if (this.client === client) this.client = undefined
      if (this.startingClient === client) this.startingClient = undefined
      this.sessionId = undefined
      client.dispose()
      throw error
    }
  }

  private detachClient(client: AcpClient): void {
    if (this.client === client) {
      this.client = undefined
      this.sessionId = undefined
    }
    if (this.startingClient === client) this.startingClient = undefined
    client.dispose()
  }

  private async send(text: string, mentions: string[], contexts: ContextAttachment[] = []): Promise<void> {
    const trimmed = text.trim()
    if (!trimmed) return
    await this.waitForIdlePrompt()
    if (this.thread.status === "running" || this.thread.status === "starting" || this.promptActive) return
    const agent = this.resolveAgent(this.thread.agentId)
    if (!agent) {
      this.thread.status = "error"
      this.thread.error = this.t("error.agentNotConfigured", { id: this.thread.agentId })
      this.scheduleThread(true)
      return
    }

    const workspaceRoot = this.workspace.root
    const resolvedMentions = Array.from(new Set(mentions.filter((mention): mention is string => typeof mention === "string" && mention.trim().length > 0)))
    if (this.thread.messages.length === 0) this.thread.title = titleFromPrompt(trimmed, this.t("thread.new"))
    this.thread.archived = false
    this.thread.updatedAt = Date.now()
    this.thread.messages.push({
      id: randomUUID(),
      role: "user",
      parts: [{ type: "text", text: trimmed }],
      contexts: contexts.length > 0 ? contexts : undefined,
      createdAt: Date.now(),
    })
    this.lastSend = { text: trimmed, mentions: resolvedMentions, contexts }
    this.thread.error = undefined
    this.thread.permission = undefined
    this.thread.status = this.sessionId && this.client?.isRunning ? "running" : "starting"
    this.appendAssistantPlaceholder()
    this.scheduleThread(true)

    const runId = ++this.runId
    this.cancelled = false
    this.promptActive = true
    let resolvePromptDone!: () => void
    const promptDone = new Promise<void>((resolveDone) => {
      resolvePromptDone = resolveDone
    })
    this.promptDone = promptDone

    try {
      if (!this.client?.isRunning || !this.sessionId) {
        this.setStartingMessage()
        const started = await this.startSession(agent, runId)
        if (!started || runId !== this.runId) return
        this.thread.status = "running"
        this.scheduleThread(true)
      }
      const blocks: unknown[] = [{ type: "text", text: trimmed }]
      for (const mention of resolvedMentions) {
        const absolute = isAbsolute(mention)
          ? mention
          : workspaceRoot
            ? resolve(workspaceRoot, mention)
            : resolve(mention)
        if (!existsSync(absolute)) continue
        blocks.push({
          type: "resource_link",
          uri: pathToFileURL(absolute).href,
          name: workspaceRoot ? relative(workspaceRoot, absolute).replace(/\\/g, "/") : basename(absolute),
        })
      }
      for (const attachment of contexts) {
        if (attachment.kind === "image") {
          const match = /^data:([^;,]+);base64,(.+)$/.exec(attachment.dataUrl ?? "")
          if (!match) continue
          blocks.push({ type: "image", mimeType: attachment.mimeType ?? match[1], data: match[2] })
          continue
        }
        const absolute = isAbsolute(attachment.path)
          ? attachment.path
          : workspaceRoot
            ? resolve(workspaceRoot, attachment.path)
            : resolve(attachment.path)
        if (attachment.kind === "selection") {
          const startLine = Math.max(1, attachment.startLine ?? 1)
          const endLine = Math.max(startLine, attachment.endLine ?? startLine)
          let selectionText = attachment.text
          if (selectionText === undefined && existsSync(absolute)) {
            selectionText = readFileSync(absolute, "utf8")
              .split(/\r?\n/)
              .slice(startLine - 1, endLine)
              .join("\n")
          }
          if (selectionText === undefined) continue
          blocks.push({
            type: "resource",
            resource: {
              uri: `${pathToFileURL(absolute).href}#L${startLine}-${endLine}`,
              mimeType: "text/plain",
              text: selectionText,
            },
          })
        } else if (existsSync(absolute)) {
          blocks.push({
            type: "resource_link",
            uri: pathToFileURL(absolute).href,
            name: workspaceRoot ? relative(workspaceRoot, absolute).replace(/\\/g, "/") : attachment.name,
          })
        }
      }
      const result = await this.client!.prompt(this.sessionId!, blocks)
      if (runId !== this.runId) return
      if (!this.cancelled && result?.stopReason && result.stopReason !== "end_turn" && result.stopReason !== "cancelled") {
        this.output.appendLine(`Prompt finished with stop reason: ${result.stopReason}`)
      }
      if (this.thread.status === "running" || this.thread.status === "starting") this.thread.status = "idle"
    } catch (error) {
      if (runId !== this.runId) return
      if (this.cancelled) {
        this.thread.status = "idle"
        this.removeEmptyAssistantMessage()
      } else {
        this.thread.status = "error"
        this.thread.error = this.threadError(error)
        this.removeEmptyAssistantMessage()
      }
    } finally {
      if (runId === this.runId) {
        this.finishRun()
      }
      resolvePromptDone()
      if (this.promptDone === promptDone) this.promptDone = undefined
    }
  }

  private finishRun(): void {
    this.thread.updatedAt = Date.now()
    this.promptActive = false
    this.cancelled = false
    this.resolveAllPermissionsCancelled()
    this.closeAllStreamingReasoning()
    if (this.thread.status === "running" || this.thread.status === "starting") this.thread.status = "idle"
    if (this.assistantMessageId) {
      const message = this.thread.messages.find((entry) => entry.id === this.assistantMessageId)
      if (message && message.parts.length === 0) {
        this.thread.messages = this.thread.messages.filter((entry) => entry.id !== message.id)
      }
      this.assistantMessageId = undefined
    }
    this.scheduleThread(true)
  }

  private cancel(): void {
    this.cancelled = true
    this.resolveAllPermissionsCancelled()
    if (this.thread.status === "starting") {
      this.runId++
      const stale = this.client ?? this.startingClient
      this.client = undefined
      this.startingClient = undefined
      this.sessionId = undefined
      stale?.dispose()
      this.promptActive = false
      this.promptDone = undefined
      this.cancelled = false
      this.closeAllStreamingReasoning()
      this.removeEmptyAssistantMessage()
      this.thread.status = "idle"
      this.scheduleThread(true)
      return
    }
    if (this.client?.isRunning && this.sessionId) this.client.cancel(this.sessionId)
    this.closeAllStreamingReasoning()
    if (this.thread.status === "running") this.thread.status = "idle"
    this.scheduleThread(true)
  }

  private async retry(): Promise<void> {
    if (!this.lastSend) return
    if (this.thread.status === "running" || this.thread.status === "starting") return
    const lastUserIndex = this.thread.messages.map((message) => message.role).lastIndexOf("user")
    if (lastUserIndex >= 0) this.thread.messages = this.thread.messages.slice(0, lastUserIndex)
    this.assistantMessageId = undefined
    const { text, mentions, contexts } = this.lastSend
    await this.send(text, mentions, contexts)
  }

  private handlePermissionRequest(
    client: AcpClient,
    params: RequestPermissionParams,
  ): Promise<RequestPermissionResponse> {
    if (this.client !== client || (this.sessionId && params.sessionId !== this.sessionId)) {
      return Promise.resolve({ outcome: { outcome: "cancelled" } })
    }
    const requestId = randomUUID()
    const permission: PendingPermission = {
      requestId,
      toolCallId: params.toolCall?.toolCallId,
      title: params.toolCall?.title ?? this.t("permission.required"),
      kind: normalizeToolKind(params.toolCall?.kind),
      options: (Array.isArray(params.options) ? params.options : []).map((option) => ({
        optionId: String(option.optionId),
        name: String(option.name ?? option.optionId),
        kind: normalizePermissionOptionKind(option.kind),
      })),
    }
    this.thread.permission = permission
    this.scheduleThread(true)
    return new Promise<RequestPermissionResponse>((resolvePermission) => {
      this.pendingPermissions.set(requestId, { resolve: resolvePermission, params })
    })
  }

  private respondPermission(requestId: string, optionId?: string, cancelled = false): void {
    const pending = this.pendingPermissions.get(requestId)
    if (!pending) return
    this.pendingPermissions.delete(requestId)
    if (this.thread.permission?.requestId === requestId) this.thread.permission = undefined
    if (cancelled || !optionId) {
      pending.resolve({ outcome: { outcome: "cancelled" } })
    } else {
      pending.resolve({ outcome: { outcome: "selected", optionId } })
    }
    this.scheduleThread(true)
  }

  private async setConfigOption(configId: string, value: string | boolean): Promise<void> {
    if (!this.client?.isRunning || !this.sessionId) return
    const client = this.client
    const sessionId = this.sessionId
    try {
      if (configId === "__mode" && typeof value === "string") {
        await client.setMode(sessionId, value)
        if (this.client !== client || this.sessionId !== sessionId) return
        const mode = this.thread.configOptions.find((option) => option.id === "__mode")
        if (mode) mode.currentValue = value
      } else {
        const response = await client.setConfigOption(sessionId, configId, value)
        if (this.client !== client || this.sessionId !== sessionId) return
        const previousMode = this.thread.configOptions.find((option) => option.id === "__mode")
        const next = normalizeConfigOptions(response.configOptions)
        if (previousMode && !next.some((option) => option.category === "mode")) next.push(previousMode)
        this.thread.configOptions = next
      }
      this.thread.error = undefined
      this.scheduleThread(true)
    } catch (error) {
      if (this.client !== client) return
      this.thread.error = this.t("error.couldNotUpdateSetting", { error: this.threadError(error) })
      this.scheduleThread(true)
    }
  }

  private handleSessionUpdate(params: Record<string, unknown>): void {
    const update = params.update
    if (!update || typeof update !== "object") return
    const data = update as Record<string, unknown>
    const kind = data.sessionUpdate
    if (typeof kind !== "string") return

    switch (kind) {
      case "agent_message_chunk": {
        const content = data.content as Record<string, unknown> | undefined
        if (content?.type === "text" && typeof content.text === "string" && content.text) {
          const message = this.ensureAssistantMessage()
          this.closeReasoning(message)
          const last = message.parts.at(-1)
          if (last?.type === "text") last.text += content.text
          else message.parts.push({ type: "text", text: content.text })
        }
        break
      }
      case "agent_thought_chunk": {
        const content = data.content as Record<string, unknown> | undefined
        if (content?.type === "text" && typeof content.text === "string" && content.text) {
          const message = this.ensureAssistantMessage()
          const last = message.parts.at(-1)
          if (last?.type === "reasoning" && last.state === "streaming") {
            last.text += content.text
          } else {
            const part: ReasoningPart = {
              type: "reasoning",
              text: content.text,
              state: "streaming",
              startedAt: Date.now(),
            }
            message.parts.push(part)
          }
        }
        break
      }
      case "tool_call": {
        const message = this.ensureAssistantMessage()
        this.closeReasoning(message)
        const toolCallId = String(data.toolCallId ?? "")
        if (!toolCallId) break
        const content = normalizeToolContent(data.content)
        const existing = this.findToolPart(toolCallId)
        if (existing) {
          this.mergeToolPart(existing, data)
        } else {
          message.parts.push({
            type: "tool",
            toolCallId,
            title: typeof data.title === "string" ? data.title : this.t("tool.call"),
            kind: normalizeToolKind(data.kind),
            status: normalizeToolStatus(data.status, "pending"),
            content,
            rawInput: data.rawInput,
            rawOutput: data.rawOutput,
            locations: normalizeLocations(data.locations),
          })
        }
        break
      }
      case "tool_call_update": {
        const toolCallId = String(data.toolCallId ?? "")
        if (!toolCallId) break
        let part = this.findToolPart(toolCallId)
        if (!part) {
          const message = this.ensureAssistantMessage()
          part = {
            type: "tool",
            toolCallId,
            title: typeof data.title === "string" ? data.title : this.t("tool.call"),
            kind: normalizeToolKind(data.kind),
            status: normalizeToolStatus(data.status, "pending"),
            content: [],
          }
          message.parts.push(part)
        }
        this.mergeToolPart(part, data)
        break
      }
      case "plan": {
        const entries = normalizePlanEntries(data.entries)
        if (entries.length === 0) break
        const message = this.ensureAssistantMessage()
        const existing = message.parts.find((part) => part.type === "plan")
        if (existing && existing.type === "plan") existing.entries = entries
        else message.parts.push({ type: "plan", entries })
        break
      }
      case "available_commands_update": {
        this.thread.commands = normalizeAvailableCommands(data.availableCommands)
        break
      }
      case "current_mode_update": {
        const modeId = typeof data.currentModeId === "string" ? data.currentModeId : undefined
        if (modeId) {
          const mode = this.thread.configOptions.find((option) => option.id === "__mode" || option.category === "mode")
          if (mode) mode.currentValue = modeId
        }
        break
      }
      case "config_option_update": {
        const next = normalizeConfigOptions(data.configOptions)
        const mode = this.thread.configOptions.find((option) => option.id === "__mode")
        if (mode && !next.some((option) => option.category === "mode")) next.push(mode)
        this.thread.configOptions = next
        break
      }
      case "usage_update": {
        const usage = normalizeUsage(data)
        if (usage) this.thread.usage = usage
        break
      }
      case "session_info_update": {
        if (typeof data.title === "string" && data.title.trim()) {
          this.thread.title = data.title.trim()
          this.thread.updatedAt = Date.now()
        }
        break
      }
      default:
        return
    }
    this.scheduleThread()
  }

  private findToolPart(toolCallId: string): ToolPart | undefined {
    for (let index = this.thread.messages.length - 1; index >= 0; index--) {
      const message = this.thread.messages[index]
      if (message.role !== "assistant") continue
      for (const part of message.parts) {
        if (part.type === "tool" && part.toolCallId === toolCallId) return part
      }
    }
    return undefined
  }

  private mergeToolPart(part: ToolPart, data: Record<string, unknown>): void {
    if (typeof data.title === "string") part.title = data.title
    if (typeof data.kind === "string") part.kind = normalizeToolKind(data.kind)
    if (typeof data.status === "string") part.status = normalizeToolStatus(data.status, part.status)
    if (Array.isArray(data.content)) part.content = normalizeToolContent(data.content)
    if (data.rawInput !== undefined) part.rawInput = data.rawInput
    if (data.rawOutput !== undefined) part.rawOutput = data.rawOutput
    if (Array.isArray(data.locations)) part.locations = normalizeLocations(data.locations)
  }

  dispose(): void {
    if (this.threadSyncTimer) clearTimeout(this.threadSyncTimer)
    this.threadSyncTimer = undefined
    if (this.persistTimer) clearTimeout(this.persistTimer)
    this.persistTimer = undefined
    try {
      this.persistNow()
    } catch {
      // The workspace may already be closing.
    }
    this.runId++
    this.promptActive = false
    this.promptDone = undefined
    this.resolveAllPermissionsCancelled()
    const client = this.client ?? this.startingClient
    this.client = undefined
    this.startingClient = undefined
    this.sessionId = undefined
    client?.dispose()
    this.completion.dispose()
  }
}
