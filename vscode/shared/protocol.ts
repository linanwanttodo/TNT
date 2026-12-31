export type AgentSource = "registry" | "custom"

export interface AgentInfo {
  id: string
  name: string
  description: string
  source: AgentSource
  command: string
  args: string[]
  cwd?: string
  env?: Record<string, string>
  repository?: string
}

export interface ServerConfig {
  id: string
  name: string
  url: string
  isDefault?: boolean
}

export interface PairingCode {
  code: string
  expiresAt: string
  expiresInSeconds: number
  relayUrl: string
  qrPayload: string
}

export type PairingCodeStatus = "pending" | "scanned" | "paired" | "expired"

export interface PairedDevice {
  id: string
  displayName: string
  platform: string
  pairedAt: number
  lastSeen: number
}

export interface PairingStatus {
  code: string
  status: PairingCodeStatus
  expiresInSeconds: number
  deviceId?: string
  device?: PairedDevice
}

export type ThemeSetting = "auto" | "light" | "dark"

export type Locale = "en" | "zh"

export type LanguageSetting = "auto" | "en" | "zh"

export type CompletionProvider = "off" | "auto" | "copilot" | "custom"

export interface CompletionSettings {
  enabled: boolean
  provider: CompletionProvider
  baseUrl: string
  model: string
  hasApiKey: boolean
}

export interface CompletionStatus {
  state: "off" | "ready" | "unavailable" | "error"
  detail: string
}

export interface ContextAttachment {
  id: string
  kind: "file" | "selection" | "image"
  path: string
  name: string
  startLine?: number
  endLine?: number
  text?: string
  mimeType?: string
  dataUrl?: string
  /** Inline mention inserted into the prompt text, e.g. @src/app.ts or [Image #1]. */
  token?: string
}

export interface Settings {
  defaultAgentId: string
  enabledAgentIds: string[]
  servers: ServerConfig[]
  activeServerId: string
  theme: ThemeSetting
  language: LanguageSetting
  completion: CompletionSettings
}

export interface WorkspaceInfo {
  name: string
  root: string | null
}

export interface RegistryAgentInfo {
  id: string
  name: string
  description: string
}

export interface ThreadSummary {
  id: string
  title: string
  agentId: string
  updatedAt: number
  archived: boolean
}

export interface AppState {
  agents: AgentInfo[]
  registry: RegistryAgentInfo[]
  settings: Settings
  workspace: WorkspaceInfo
  acpConfigPath: string | null
  acpConfigExists: boolean
  acpError?: string
  resolvedTheme: "light" | "dark"
  resolvedLocale: Locale
  threads: ThreadSummary[]
  completionStatus: CompletionStatus
  version: string
}

export type ToolKind =
  | "read"
  | "edit"
  | "delete"
  | "move"
  | "search"
  | "execute"
  | "think"
  | "fetch"
  | "switch_mode"
  | "other"

export type ToolStatus = "pending" | "in_progress" | "completed" | "failed"

export type ToolContent =
  | { type: "text"; text: string }
  | { type: "diff"; path: string; oldText?: string; newText: string }
  | { type: "terminal"; terminalId: string }

export interface ToolPart {
  type: "tool"
  toolCallId: string
  title: string
  kind: ToolKind
  status: ToolStatus
  content: ToolContent[]
  rawInput?: unknown
  rawOutput?: unknown
  locations?: { path: string; line?: number }[]
}

export interface TextPart {
  type: "text"
  text: string
}

export interface ReasoningPart {
  type: "reasoning"
  text: string
  state: "streaming" | "done"
  startedAt: number
  durationMs?: number
}

export interface PlanEntry {
  content: string
  status: "pending" | "in_progress" | "completed"
  priority?: "high" | "medium" | "low"
}

export interface PlanPart {
  type: "plan"
  entries: PlanEntry[]
}

export type MessagePart = TextPart | ReasoningPart | ToolPart | PlanPart

export interface UiMessage {
  id: string
  role: "user" | "assistant"
  parts: MessagePart[]
  createdAt: number
  agentId?: string
  durationMs?: number
  contexts?: ContextAttachment[]
}

export interface ConfigOptionChoice {
  value: string
  name: string
  description?: string
}

export interface ConfigOption {
  id: string
  name: string
  description?: string
  category?: string
  type: "select" | "boolean"
  currentValue: string | boolean
  options: ConfigOptionChoice[]
}

export interface PermissionOption {
  optionId: string
  name: string
  kind: "allow_once" | "allow_always" | "reject_once" | "reject_always"
}

export interface PendingPermission {
  requestId: string
  toolCallId?: string
  title: string
  kind?: ToolKind
  options: PermissionOption[]
}

export interface ContextUsage {
  used: number
  size: number
  cost?: { amount: number; currency: string }
}

export interface SlashCommand {
  name: string
  description: string
  inputHint?: string
}

export interface ThreadState {
  id: string
  title: string
  agentId: string
  status: "idle" | "starting" | "running" | "error"
  messages: UiMessage[]
  configOptions: ConfigOption[]
  commands: SlashCommand[]
  usage?: ContextUsage
  permission?: PendingPermission
  error?: string
  sessionId?: string
  updatedAt: number
  archived?: boolean
}

export type WebviewMessage =
  | { type: "ready" }
  | { type: "chat/send"; text: string; mentions?: string[]; contexts?: ContextAttachment[] }
  | { type: "chat/cancel" }
  | { type: "chat/new"; agentId?: string }
  | { type: "thread/select"; threadId: string }
  | { type: "thread/archive"; threadId: string; archived: boolean }
  | { type: "thread/setAgent"; agentId: string }
  | { type: "config/set"; configId: string; value: string | boolean }
  | { type: "permission/respond"; requestId: string; optionId?: string; cancelled?: boolean }
  | { type: "files/search"; query: string }
  | { type: "settings/update"; patch: Partial<Settings> }
  | {
      type: "completion/update"
      patch: Partial<Omit<CompletionSettings, "hasApiKey">> & { apiKey?: string }
    }
  | { type: "agents/enable"; agentId: string; enabled: boolean }
  | { type: "agents/openAcpConfig" }
  | { type: "agents/refresh" }
  | { type: "thread/retry" }
  | { type: "pairing/create" }
  | { type: "pairing/status"; code: string }
  | { type: "pairing/devices" }
  | { type: "pairing/remove"; deviceId: string }
  | { type: "ui/openFile"; path: string; line?: number }
  | { type: "ui/openExternal"; url: string }
  | { type: "ui/toast"; message: string }

export type HostMessage =
  | { type: "state"; state: AppState }
  | { type: "thread"; thread: ThreadState }
  | { type: "threads"; threads: ThreadSummary[]; activeThreadId: string }
  | { type: "theme"; resolvedTheme: "light" | "dark" }
  | { type: "files"; query: string; files: string[] }
  | { type: "open-settings" }
  | { type: "editor/selection"; attachment: ContextAttachment }
  | { type: "chat/focus" }
  | { type: "pairing/code"; pairing?: PairingCode; error?: string }
  | { type: "pairing/status"; status?: PairingStatus; error?: string }
  | { type: "pairing/devices"; devices?: PairedDevice[]; error?: string }
