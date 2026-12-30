// 引擎服务上下文：一轮对话用到的宿主端口（聊天历史、权限、系统提示词、模型、
// hook、MCP、会话等）统一挂在这里，由宿主按轮注入；Go 用 context.Context 代替
// TS 的 AsyncLocalStorage，因此并发会话天然按 context 隔离。
//
// 来源：core/engine/context.ts
package engine

import (
	"context"
	"fmt"
	"sync"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/permissions"
	"github.com/linanwanttodo/TNT/internal/core/utils"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

// QuizAnswer 是问答题的答案集合。
type QuizAnswer = map[string]any

// QuizQuestion 是 AskQuestion 的题目。
type QuizQuestion struct {
	ID            string   `json:"id"`
	Question      string   `json:"question"`
	Placeholder   string   `json:"placeholder,omitempty"`
	Header        string   `json:"header,omitempty"`
	OtherLabel    string   `json:"otherLabel,omitempty"`
	Preview       string   `json:"preview,omitempty"`
	Body          string   `json:"body,omitempty"`
	DefaultOption string   `json:"defaultOption,omitempty"`
	Options       []string `json:"options,omitempty"`
	MultiSelect   bool     `json:"multiSelect,omitempty"`
	AllowOther    bool     `json:"allowOther,omitempty"`
	AllowEmpty    bool     `json:"allowEmpty,omitempty"`
}

// QuizPort 是 AskQuestion 的问答去处。
type QuizPort interface {
	AskQuestions(ctx context.Context, questions []QuizQuestion, toolCallID string, signal context.Context) (QuizAnswer, error)
}

// TodoHistoryPort 是 Todo 回放状态的历史来源。
type TodoHistoryPort interface {
	GetHistory() []core.ChatHistoryItem
}

// HookInput / HookEventResult 是 hooks/types.ts 的最小镜像。
// shortcut: core/hooks/types.ts（batch 09）未落盘，先镜像用到的最小字段。
type HookInput map[string]any

// HookEventResult 是 hook 事件结果的最小镜像。
type HookEventResult struct {
	PermissionRequestDecision  *HookPermissionDecision
	UpdatedInput               map[string]any
	BlockReason                string
	AdditionalContext          string
	Blocked                    bool
	HasPermissionRequestResult bool
}

// HookPermissionDecision 是 PermissionRequest hook 的判定。
type HookPermissionDecision struct {
	Behavior     string // "allow" | "deny"
	UpdatedInput map[string]any
	Message      string
}

// HooksPort 是 hook 事件的去处。
type HooksPort interface {
	IsReady() bool
	FireEvent(ctx context.Context, input HookInput) (HookEventResult, error)
	CommonFields() (sessionID, transcriptPath, cwd, permissionMode string)
}

// McpPort 是 MCP 工具调用的去处。
type McpPort interface {
	RunTool(ctx context.Context, name string, args map[string]any, serverName string) (any, error)
	GetState() any
}

// GitAiIntegrationPort 是可选的 git AI 集成：只观测编辑类工具。
type GitAiIntegrationPort interface {
	TrackToolUse(ctx context.Context, name string, arguments any, hookEventName string) error
}

// ChatHistoryPort 是聊天历史服务端口。
type ChatHistoryPort interface {
	IsReady() bool
	GetHistory() []core.ChatHistoryItem
	GetHistoryForLLM(compactionIndex *int) []core.ChatHistoryItem
	AddUserMessage(content core.MessageContent, contextItems ...any) core.ChatHistoryItem
	AddAssistantMessage(content string, toolCalls any, usage any, reasoning string) core.ChatHistoryItem
	AddToolResult(toolCallID string, result string, status string)
	AddHistoryItem(item core.ChatHistoryItem) core.ChatHistoryItem
	SetHistory(history []core.ChatHistoryItem)
	UpdateToolStatus(toolCallID string, status string)
	// GetSessionID 返回历史所属会话 id，没有则返回空串。
	GetSessionID() string
}

// ToolPermissionsState 是权限端口的状态快照。
type ToolPermissionsState struct {
	// Permissions 是宿主持有的权限表（permissions.ToolPermissions）。
	// 以 any 保存，供工具层与流式引擎按各自类型断言读取。
	Permissions any
	CurrentMode permissions.PermissionMode
	IsHeadless  bool
}

// ToolPermissionsPort 是权限服务端口。
type ToolPermissionsPort interface {
	IsHeadless() bool
	GetState() ToolPermissionsState
	GetCurrentMode() permissions.PermissionMode
	// RefreshFromEngine 在 always 授权重解析策略表后把引擎状态镜像回宿主。
	RefreshFromEngine()
	// SwitchMode 切换宿主的权限模式（EnterPlanMode/ExitPlanMode）。
	SwitchMode(mode permissions.PermissionMode)
}

// SystemMessageSection 是系统提示词分节（name 为分节 id）。
type SystemMessageSection struct {
	Name string `json:"name"`
	Text string `json:"text"`
}

// SystemMessagePort 是系统提示词服务端口。
type SystemMessagePort interface {
	GetSystemMessage(mode string) (string, error)
	GetSystemMessageSections(mode string) ([]SystemMessageSection, error)
}

// ModelState 是模型服务状态。
type ModelState struct {
	LlmAPI    apis.BaseLlmApi
	Model     *utils.ModelConfig
	Assistant any
}

// ModelPort 是模型服务端口。
type ModelPort interface {
	GetState() ModelState
}

// SessionState 是会话当前状态快照。
type SessionState struct {
	History []core.ChatHistoryItem
}

// SessionPort 是宿主会话端口：缓存键、历史副本与代次替换。
type SessionPort interface {
	SessionID() string
	ConversationID() string
	PromptCacheKey() string
	Current() SessionState
	HistoryGeneration() int
	ReplaceHistoryIfGeneration(generation int, history []core.ChatHistoryItem) bool
	TrackUsage(cost float64, usage any, requestKind any, unpriced bool, meta any)
}

// EngineServices 是一轮对话的宿主服务集合。
// 跨批次的端口（权限引擎、MCP、hook 等）先以 any 占位，避免与未落盘批次耦合。
// shortcut: PermissionEngine/MCP/Hooks 等字段类型待对应批次（09/16/08）落盘后收紧。
type EngineServices struct {
	ChatHistory     ChatHistoryPort
	ToolPermissions ToolPermissionsPort
	SystemMessage   SystemMessagePort
	Model           ModelPort
	// Emit 是宿主的轮次事件出口；nil 时沿用进程级事件总线。
	Emit func(event any)
	// PermissionManager 是审批提示端口（ToolPermissionManager）。
	PermissionManager *permissions.ToolPermissionManager
	// Quiz 是 AskQuestion 的去处。
	Quiz QuizPort
	// CommandInput 是等待 stdin 命令的输入端口。
	CommandInput any
	// TodoHistory 是 Todo 回放的历史来源。
	TodoHistory TodoHistoryPort
	// PermissionEngine 是本会话的权限引擎。
	PermissionEngine *permissions.PermissionEngine
	// Hooks 是 hook 事件出口。
	Hooks HooksPort
	// MCP 是 MCP 工具调用出口。
	MCP McpPort
	// GitAiIntegration 是宿主 git AI 集成。
	GitAiIntegration GitAiIntegrationPort
	// QueueMessage 把消息投递到运行中界面的队列并唤醒它。
	QueueMessage func(message string) bool
	// PublishEvent 把事件发布到当前轮次的流上。
	PublishEvent func(event any)
	// InteractivePermissions 表示界面会在复合工具运行中渲染权限提示。
	InteractivePermissions bool
	// Tools 是宿主提供的工具清单；nil 时沿用 CLI 注册表。
	Tools []string
	// AdvisorSettings 返回统一设置里的 advisor 段。
	AdvisorSettings func() any
	// SessionID 返回宿主保管的会话 id。
	SessionID func() string
	// Session 是本轮所属会话的实时端口。
	Session SessionPort
}

type servicesKey struct{}

type hostedSessionKey struct{}

// hostedSession 是会话作用域（对应 sessionScope.ts 的 HostedSession）。
type hostedSession struct {
	sessionID      string
	conversationID string
	promptCacheKey string
}

var (
	defaultMu                     sync.RWMutex
	defaultEngineServicesProvider func() *EngineServices
)

// RegisterDefaultEngineServices 注册进程级默认服务提供者（CLI/ACP worker 启动时一次）。
// 一个进程运行多会话的宿主不注册，而是每轮用 RunWithEngineServices 注入。
func RegisterDefaultEngineServices(provider func() *EngineServices) {
	defaultMu.Lock()
	defaultEngineServicesProvider = provider
	defaultMu.Unlock()
}

// ResetDefaultEngineServices 清空默认提供者，等价于 TS 测试里的 vi.resetModules()。
func ResetDefaultEngineServices() {
	defaultMu.Lock()
	defaultEngineServicesProvider = nil
	defaultMu.Unlock()
}

// WithEngineServices 把显式服务集合挂到 context 上。
func WithEngineServices(ctx context.Context, services *EngineServices) context.Context {
	return context.WithValue(ctx, servicesKey{}, services)
}

// RunWithEngineServices 在显式服务集合下运行一轮。
// 服务集合若带会话，也会把该会话标记为当前作用域，让按会话 id 记账的存储彼此分开。
func RunWithEngineServices(ctx context.Context, services *EngineServices, run func(context.Context)) {
	runCtx := WithEngineServices(ctx, services)
	if services != nil && services.Session != nil && services.Session.SessionID() != "" {
		runCtx = context.WithValue(runCtx, hostedSessionKey{}, &hostedSession{
			sessionID:      services.Session.SessionID(),
			conversationID: services.Session.ConversationID(),
			promptCacheKey: services.Session.PromptCacheKey(),
		})
	}
	run(runCtx)
}

// RunWithEngineServicesResult 是泛型版的 RunWithEngineServices。
func RunWithEngineServicesResult[T any](ctx context.Context, services *EngineServices, run func(context.Context) T) T {
	var result T
	RunWithEngineServices(ctx, services, func(runCtx context.Context) {
		result = run(runCtx)
	})
	return result
}

// TryEngineServices 返回当前作用域的服务集合；未在显式作用域内时回退默认提供者。
func TryEngineServices(ctx context.Context) (*EngineServices, bool) {
	if ctx != nil {
		if scoped, ok := ctx.Value(servicesKey{}).(*EngineServices); ok && scoped != nil {
			return scoped, true
		}
	}
	defaultMu.RLock()
	provider := defaultEngineServicesProvider
	defaultMu.RUnlock()
	if provider != nil {
		return provider(), true
	}
	return nil, false
}

// GetEngineServices 返回当前作用域的服务集合；两者都没有时 panic，
// 而不是回退到宿主可能从未初始化的进程级单例。
func GetEngineServices(ctx context.Context) *EngineServices {
	if services, ok := TryEngineServices(ctx); ok {
		return services
	}
	panic("engineServices() was called outside runWithEngineServices and no default provider is registered")
}

// HasEngineServices 报告当前 context 是否被显式注入了服务集合。
func HasEngineServices(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	scoped, ok := ctx.Value(servicesKey{}).(*EngineServices)
	return ok && scoped != nil
}

func currentHostedSession(ctx context.Context) *hostedSession {
	if ctx == nil {
		return nil
	}
	if hosted, ok := ctx.Value(hostedSessionKey{}).(*hostedSession); ok {
		return hosted
	}
	return nil
}

// CurrentEngineConversationID 返回委派运行所代理的会话 id：宿主指定了发起会话就用它，
// 否则用自己的会话 id。审批与审计按该 id 归档，覆盖整个委派子树。
func CurrentEngineConversationID(ctx context.Context) string {
	if hosted := currentHostedSession(ctx); hosted != nil {
		if hosted.conversationID != "" {
			return hosted.conversationID
		}
		return hosted.sessionID
	}
	services := GetEngineServices(ctx)
	if services.Session != nil {
		if id := services.Session.ConversationID(); id != "" {
			return id
		}
	}
	return CurrentEngineSessionID(ctx)
}

// CurrentEngineSessionID 返回当前轮所属会话 id：宿主给了会话端口就用它，
// 否则取服务集合上的会话 id、SessionID 回调或历史服务。
func CurrentEngineSessionID(ctx context.Context) string {
	return engineSessionID(ctx, GetEngineServices(ctx))
}

// TryCurrentEngineSessionID 与 CurrentEngineSessionID 相同，但不在引擎服务作用域内时返回空串。
func TryCurrentEngineSessionID(ctx context.Context) string {
	if hosted := currentHostedSession(ctx); hosted != nil && hosted.sessionID != "" {
		return hosted.sessionID
	}
	services, ok := TryEngineServices(ctx)
	if !ok {
		return ""
	}
	return engineSessionID(ctx, services)
}

func engineSessionID(ctx context.Context, services *EngineServices) string {
	if hosted := currentHostedSession(ctx); hosted != nil && hosted.sessionID != "" {
		return hosted.sessionID
	}
	if services.Session != nil {
		if id := services.Session.SessionID(); id != "" {
			return id
		}
	}
	if services.SessionID != nil {
		if id := services.SessionID(); id != "" {
			return id
		}
	}
	if services.ChatHistory != nil {
		return services.ChatHistory.GetSessionID()
	}
	return ""
}

// SessionPromptCacheKey 返回当前轮次的 prompt cache key（会话端口优先）。
func SessionPromptCacheKey(ctx context.Context) *string {
	if hosted := currentHostedSession(ctx); hosted != nil && hosted.promptCacheKey != "" {
		key := hosted.promptCacheKey
		return &key
	}
	if services, ok := TryEngineServices(ctx); ok && services.Session != nil {
		if key := services.Session.PromptCacheKey(); key != "" {
			return &key
		}
	}
	return nil
}

// EnsureChatHistory 在服务集合缺少聊天历史端口时返回错误，避免调用方 nil 解引用。
func (s *EngineServices) EnsureChatHistory() error {
	if s == nil || s.ChatHistory == nil {
		return fmt.Errorf("chatHistory service is not available")
	}
	return nil
}
