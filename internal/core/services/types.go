// 服务层共享类型：生命周期状态、各服务状态结构、MCP 连接信息与更新状态。
//
// 来源：core/services/types.ts
package services

import (
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/permissions"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/markdown"
)

// ServiceState 是服务生命周期状态。
type ServiceState = string

const (
	ServiceStateIdle    ServiceState = "idle"
	ServiceStateLoading ServiceState = "loading"
	ServiceStateReady   ServiceState = "ready"
	ServiceStateError   ServiceState = "error"
)

// ServiceResult 是带状态跟踪的服务结果。
type ServiceResult[T any] struct {
	Value       T
	State       ServiceState
	Error       error
	LastUpdated *time.Time
}

// ConfigServiceState 是配置服务状态。
type ConfigServiceState struct {
	Config        *config.AssistantUnrolled `json:"config"`
	ConfigPath    *string                   `json:"configPath,omitempty"`
	SelectedModel *string                   `json:"selectedModel,omitempty"`
}

// ModelServiceState 是模型服务状态。
type ModelServiceState struct {
	LlmApi    config.BaseLlmApi         `json:"llmApi"`
	Model     *config.ModelConfig       `json:"model"`
	Assistant *config.AssistantUnrolled `json:"assistant"`
}

// MCPServerStatus 是单个 MCP 服务器连接状态。
type MCPServerStatus = string

const (
	MCPServerStatusIdle       MCPServerStatus = "idle"
	MCPServerStatusConnecting MCPServerStatus = "connecting"
	MCPServerStatusConnected  MCPServerStatus = "connected"
	MCPServerStatusError      MCPServerStatus = "error"
)

// MCPTool 是 MCP 工具定义（SDK 返回的 JSON 对象）。
type MCPTool = map[string]any

// MCPPrompt 是 MCP 提示词定义。
type MCPPrompt = map[string]any

// MCPRequestOptions 是服务器的 TLS/请求头选项。
type MCPRequestOptions struct {
	VerifySsl *bool             `json:"verifySsl,omitempty"`
	Headers   map[string]string `json:"headers,omitempty"`
}

// MCPServerConfig 对应 AssistantConfig.mcpServers 的一个条目。
type MCPServerConfig struct {
	Name           string             `json:"name"`
	Command        string             `json:"command,omitempty"`
	Args           []string           `json:"args,omitempty"`
	Env            map[string]string  `json:"env,omitempty"`
	Cwd            string             `json:"cwd,omitempty"`
	URL            string             `json:"url,omitempty"`
	Type           string             `json:"type,omitempty"`
	APIKey         string             `json:"apiKey,omitempty"`
	SourceSlug     string             `json:"sourceSlug,omitempty"`
	Concurrency    string             `json:"concurrency,omitempty"`
	RequestOptions *MCPRequestOptions `json:"requestOptions,omitempty"`
}

// MCPConnectionInfo 是一个 MCP 连接的公开状态。
type MCPConnectionInfo struct {
	Config   MCPServerConfig `json:"config"`
	Status   MCPServerStatus `json:"status"`
	Tools    []MCPTool       `json:"tools"`
	Prompts  []MCPPrompt     `json:"prompts"`
	Error    string          `json:"error,omitempty"`
	Warnings []string        `json:"warnings"`
}

// MCPServiceState 是 MCP 服务的整体状态。
type MCPServiceState struct {
	McpService  any                 `json:"mcpService"`
	Connections []MCPConnectionInfo `json:"connections"`
	Tools       []MCPTool           `json:"tools"`
	Prompts     []MCPPrompt         `json:"prompts"`
}

// UpdateStatus 是更新状态枚举。
type UpdateStatus string

const (
	UpdateStatusIdle     UpdateStatus = "idle"
	UpdateStatusChecking UpdateStatus = "checking"
	UpdateStatusUpdating UpdateStatus = "updating"
	UpdateStatusUpdated  UpdateStatus = "updated"
	UpdateStatusError    UpdateStatus = "error"
)

// UpdateServiceState 是更新服务状态。
type UpdateServiceState struct {
	Error             error        `json:"error"`
	Progress          *int         `json:"progress"`
	LatestVersion     *string      `json:"latestVersion"`
	Status            UpdateStatus `json:"status"`
	Message           string       `json:"message"`
	CurrentVersion    string       `json:"currentVersion"`
	AutoUpdate        bool         `json:"autoUpdate"`
	IsAutoUpdate      bool         `json:"isAutoUpdate"`
	IsUpdateAvailable bool         `json:"isUpdateAvailable"`
}

// ApiClientServiceState 是平台 API 客户端服务状态。
type ApiClientServiceState struct {
	APIClient any `json:"apiClient"`
}

// StorageSyncServiceState 是存储同步服务状态。
type StorageSyncServiceState struct {
	IsEnabled    bool    `json:"isEnabled"`
	StorageID    string  `json:"storageId,omitempty"`
	LastUploadAt *int64  `json:"lastUploadAt,omitempty"`
	LastError    *string `json:"lastError"`
}

// AgentFileModel 是 agent 文件里声明的模型名。
type AgentFileModel struct {
	Name string `json:"name"`
}

// AgentFileServiceState 是 agent 文件服务状态。
type AgentFileServiceState struct {
	AgentFile      *markdown.AgentFile `json:"agentFile"`
	Slug           *string             `json:"slug"`
	AgentFileModel *AgentFileModel     `json:"agentFileModel"`
	ParsedTools    any                 `json:"parsedTools"`
	ParsedRules    any                 `json:"parsedRules"`
}

// ToolPermissionServiceState 是工具权限服务状态。
type ToolPermissionServiceState struct {
	Permissions permissions.ToolPermissions `json:"permissions"`
	CurrentMode permissions.PermissionMode  `json:"currentMode"`
	IsHeadless  bool                        `json:"isHeadless"`
}

// 服务名常量，避免字符串拼错。
const (
	ServiceNameAuth               = "auth"
	ServiceNameConfig             = "config"
	ServiceNameModel              = "model"
	ServiceNameMCP                = "mcp"
	ServiceNameAPIClient          = "apiClient"
	ServiceNameToolPermissions    = "toolPermissions"
	ServiceNameFileIndex          = "fileIndex"
	ServiceNameResourceMonitoring = "resourceMonitoring"
	ServiceNameSystemMessage      = "systemMessage"
	ServiceNameChatHistory        = "chatHistory"
	ServiceNameUpdate             = "update"
	ServiceNameStorageSync        = "storageSync"
	ServiceNameAgentFile          = "agentFile"
	ServiceNameGitAIIntegration   = "gitAiIntegration"
	ServiceNameBackgroundJobs     = "backgroundJobs"
	ServiceNameQuiz               = "quiz"
	ServiceNameHooks              = "hooks"
	ServiceNameTeam               = "team"
)

// ServiceNames 是服务名常量表（与 TS 的 SERVICE_NAMES 对齐）。
var ServiceNames = map[string]string{
	"AUTH":                ServiceNameAuth,
	"CONFIG":              ServiceNameConfig,
	"MODEL":               ServiceNameModel,
	"MCP":                 ServiceNameMCP,
	"API_CLIENT":          ServiceNameAPIClient,
	"TOOL_PERMISSIONS":    ServiceNameToolPermissions,
	"FILE_INDEX":          ServiceNameFileIndex,
	"RESOURCE_MONITORING": ServiceNameResourceMonitoring,
	"SYSTEM_MESSAGE":      ServiceNameSystemMessage,
	"CHAT_HISTORY":        ServiceNameChatHistory,
	"UPDATE":              ServiceNameUpdate,
	"STORAGE_SYNC":        ServiceNameStorageSync,
	"AGENT_FILE":          ServiceNameAgentFile,
	"GIT_AI_INTEGRATION":  ServiceNameGitAIIntegration,
	"BACKGROUND_JOBS":     ServiceNameBackgroundJobs,
	"QUIZ":                ServiceNameQuiz,
	"HOOKS":               ServiceNameHooks,
	"TEAM":                ServiceNameTeam,
}

// ServiceInitOptions 是服务初始化选项。
type ServiceInitOptions struct {
	Options                 any
	Headless                bool
	SkipOnboarding          bool
	ToolPermissionOverrides struct {
		Allow   []string
		Ask     []string
		Exclude []string
		Mode    permissions.PermissionMode
	}
}

// ServiceInitResult 是服务初始化结果。
type ServiceInitResult struct {
	WasOnboarded *bool `json:"wasOnboarded,omitempty"`
}

func nowTimeUnixMilli() int64 { return time.Now().UnixMilli() }

// 让 types.go 明确依赖 core 包类型（ServiceResult 等使用方按需引用）。
var _ = core.ChatMessage{}
