// 聊天 hook 的公共类型：属性、附件、活动权限请求、问答/命令输入状态、
// 远程服务端快照。字段与 TS 的 useChat.types.ts 一一对应。
//
// 来源：extensions/cli/src/ui/hooks/useChat.types.ts
package hooks

import (
	"github.com/linanwanttodo/TNT/internal/cli/ui/commands"
	"github.com/linanwanttodo/TNT/internal/core"
	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
	sdk "github.com/linanwanttodo/TNT/internal/packages/sdk"
)

// UseChatProps 是聊天 hook 的输入。
type UseChatProps struct {
	LLMAPI    apis.BaseLlmApi
	Assistant sdk.AssistantConfig
	Model     *schemas.ModelConfig
	// MaxSteps 是一轮允许的模型轮数，超出即截断。
	MaxSteps                *int
	// FullMode 在会话开始时开启全量工具与完整提示。
	FullMode                bool
	OnShowMCPSelector       func()
	OnShowMcpMarketplace    func()
	OnShowPluginsBrowser    func()
	OnShowUsageScreen       func()
	OnShowSkillsBrowser     func()
	OnShowUpdateSelector    func()
	OnShowThemeSelector     func()
	OnShowLanguageSelector  func()
	OnShowConfigSelector    func()
	OnShowModelSelector     func()
	OnShowThinkingSelector  func()
	OnShowSessionSelector   func()
	OnShowSubagentsSelector func()
	OnShowTreeSelector      func()
	OnShowTeamTasksSelector func()
	OnLoadSession           func(sessionID string)
	OnShowJobsSelector      func()
	OnShowTaskBoard         func()
	OnShowExportSelector    func()
	OnShowReport            func(title, body string)
	OnReload                func()
	OnClear                 func()
	OnRefreshStatic         func()
	OnShowDiff              func(diffContent string)
	OnShowStatusMessage     func(message string)
	InitialPrompt           string
	// SessionID 是恢复时指定要打开的会话；省略表示最新的根会话。
	SessionID         string
	Fork              string
	RemoteURL         string
	RemoteToken       string
	AdditionalRules   []string
	AdditionalPrompts []string
	Resume            bool
	// 远程模式属性。
	IsRemoteMode bool
	// IsReadOnlySession 为真表示打开了委派转录：斜杠命令仍可用以便离开，
	// 但新轮次会被拒绝。
	IsReadOnlySession bool
}

// AttachedFile 是随消息附带的文件。
type AttachedFile struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

// ActivePermissionRequest 是等待用户回答的工具权限请求。
type ActivePermissionRequest struct {
	ToolName             string                   `json:"toolName"`
	ToolArgs             any                      `json:"toolArgs"`
	RequestID            string                   `json:"requestId"`
	ToolCallPreview      []core.PermissionPreview `json:"toolCallPreview,omitempty"`
	HasDynamicEvaluation bool                     `json:"hasDynamicEvaluation,omitempty"`
}

// ActiveQuizQuestion 是等待回答的问答事件。
type ActiveQuizQuestion = coreservices.QuestionRequestedEvent

// ActiveCommandInput 是等待标准输入的命令请求。
type ActiveCommandInput = coreservices.CommandInputRequest

// RemotePendingPermission 是远程服务端的待处理权限请求。
type RemotePendingPermission struct {
	ToolName        string `json:"toolName"`
	ToolArgs        any    `json:"toolArgs"`
	RequestID       string `json:"requestId"`
	ToolCallPreview []any  `json:"toolCallPreview,omitempty"`
}

// RemoteServerState 是远程服务端的完整快照（/state 的响应）。
type RemoteServerState struct {
	Session            *core.Session            `json:"session,omitempty"`
	IsProcessing       bool                     `json:"isProcessing"`
	MessageQueueLength int                      `json:"messageQueueLength"`
	PendingPermission  *RemotePendingPermission `json:"pendingPermission,omitempty"`
}

// SlashCommandResult 是斜杠命令结果（同 commands.SlashCommandResult）。
type SlashCommandResult = commands.SlashCommandResult
