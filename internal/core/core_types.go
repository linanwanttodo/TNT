// Package core 定义 TNT 核心共享类型（对应 TS 的 core/index.d.ts 声明文件）。
// 这些类型是协议、会话持久化、模型配置、工具与 IDE 接口的共同词汇。
// 来源：core/index.d.ts
package core

import (
	"context"
	"net/url"
)

// 说明：TS 中的字面量联合类型（如 ChatMessageRole、ToolStatus、TemplateType）
// 在 Go 中保留为命名 string 类型，常量列出合法取值；对象联合（ChatMessage、Tool）
// 展平成带判别字段的结构体，便于 JSON 往返读写。
// shortcut: 联合类型展平后不阻止同时出现多个分支的字段，校验交给反序列化方。

type (
	// ComponentName 是通用标识字符串。
	ComponentName = string
	// ModelRole 对应 config-yaml 的 ModelRole，暂用 string 占位。
	ModelRole = string
	// ToolPolicy 对应 terminal-security 的 ToolPolicy，暂用 any 占位。
	ToolPolicy = any
	// DataDestination 对应 config-yaml 的 DataDestination，暂用 any 占位。
	DataDestination = any
	// OnboardingModes 对应 protocol/core 的 OnboardingModes。
	OnboardingModes = string
	// LLMConfigurationStatuses 对应 llm/constants 的配置状态枚举。
	LLMConfigurationStatuses = string
	// PromptTemplates 对应 config-yaml 的提示词模板集合，暂用 map 占位。
	PromptTemplates = map[string]string
)

// ChunkWithoutID 是索引切片。
type ChunkWithoutID struct {
	Content       string         `json:"content"`
	StartLine     int            `json:"startLine"`
	EndLine       int            `json:"endLine"`
	Signature     string         `json:"signature,omitempty"`
	OtherMetadata map[string]any `json:"otherMetadata,omitempty"`
}

// Chunk 是带文件位置与摘要的索引切片。
type Chunk struct {
	ChunkWithoutID
	Digest   string `json:"digest"`
	Filepath string `json:"filepath"`
	Index    int    `json:"index"`
}

// IndexingProgressUpdate 是索引进度事件。
type IndexingProgressUpdate struct {
	Progress           float64  `json:"progress"`
	Desc               string   `json:"desc"`
	ShouldClearIndexes bool     `json:"shouldClearIndexes,omitempty"`
	Status             string   `json:"status"`
	DebugInfo          string   `json:"debugInfo,omitempty"`
	Warnings           []string `json:"warnings,omitempty"`
}

// IndexingStatus 是 docs 等索引的状态快照。
type IndexingStatus struct {
	ID                   string  `json:"id"`
	Type                 string  `json:"type"`
	Progress             float64 `json:"progress"`
	Description          string  `json:"description"`
	Status               string  `json:"status"`
	EmbeddingsProviderID string  `json:"embeddingsProviderId,omitempty"`
	IsReindexing         bool    `json:"isReindexing,omitempty"`
	DebugInfo            string  `json:"debugInfo,omitempty"`
	Title                string  `json:"title"`
	Icon                 string  `json:"icon,omitempty"`
	URL                  string  `json:"url,omitempty"`
}

// PromptTemplateFunction 是动态提示词模板函数。
type PromptTemplateFunction func(history []ChatMessage, otherData map[string]string) any

// PromptTemplate 是字符串模板或函数模板。
type PromptTemplate any

// ILLM 是所有语言模型提供者的统一接口。
type ILLM interface {
	ProviderName() string
	UnderlyingProviderName() string

	Complete(ctx context.Context, prompt string, options *LLMFullCompletionOptions) (string, error)
	// StreamComplete 逐段产出补全文本，返回完整交互日志。
	StreamComplete(ctx context.Context, prompt string, options *LLMFullCompletionOptions, emit func(string) error) (PromptLog, error)
	StreamFim(ctx context.Context, prefix, suffix string, options *LLMFullCompletionOptions, emit func(string) error) (PromptLog, error)
	StreamChat(ctx context.Context, messages []ChatMessage, options *LLMFullCompletionOptions, messageOptions *MessageOption, emit func(ChatMessage) error) (PromptLog, error)
	Chat(ctx context.Context, messages []ChatMessage, options *LLMFullCompletionOptions) (ChatMessage, error)
	CompileChatMessages(ctx context.Context, messages []ChatMessage, options LLMFullCompletionOptions) (CompiledChatMessagesReport, error)
	Embed(ctx context.Context, chunks []string) ([][]float64, error)
	Rerank(ctx context.Context, query string, chunks []Chunk) ([]float64, error)
	CountTokens(text string) int
	SupportsImages() bool
	SupportsCompletions() bool
	SupportsPrefill() bool
	SupportsFim() bool
	ListModels(ctx context.Context) ([]string, error)
	RenderPromptTemplate(template PromptTemplate, history []ChatMessage, otherData map[string]string, canPutWordsInModelsMouth bool) any
	GetConfigurationStatus() LLMConfigurationStatuses
}

// ModelInstaller 负责按需安装模型。
type ModelInstaller interface {
	InstallModel(ctx context.Context, modelName string, progressReporter func(task string, increment, total float64)) (any, error)
	IsInstallingModel(ctx context.Context, modelName string) (bool, error)
}

// ContextProviderType 是上下文提供者类型。
type ContextProviderType string

const (
	ContextProviderTypeNormal  ContextProviderType = "normal"
	ContextProviderTypeQuery   ContextProviderType = "query"
	ContextProviderTypeSubmenu ContextProviderType = "submenu"
)

// ContextIndexingType 是上下文提供者依赖的索引类型。
type ContextIndexingType string

// ContextProviderDescription 描述一个上下文提供者。
type ContextProviderDescription struct {
	Title             ContextProviderName   `json:"title"`
	DisplayTitle      string                `json:"displayTitle"`
	Description       string                `json:"description"`
	RenderInlineAs    string                `json:"renderInlineAs,omitempty"`
	Type              ContextProviderType   `json:"type"`
	DependsOnIndexing []ContextIndexingType `json:"dependsOnIndexing,omitempty"`
}

// FetchFunction 是注入的可替换 fetch。
type FetchFunction func(url string, init any) (any, error)

// ContextProviderExtras 是获取上下文时的环境。
type ContextProviderExtras struct {
	Config             TntConfig
	FullInput          string
	EmbeddingsProvider ILLM
	Reranker           ILLM
	LLM                ILLM
	IDE                IDE
	SelectedCode       []RangeInFile
	Fetch              FetchFunction
	IsInAgentMode      bool
}

// LoadSubmenuItemsArgs 是加载子菜单的参数。
type LoadSubmenuItemsArgs struct {
	Config TntConfig
	IDE    IDE
	Fetch  FetchFunction
}

// CustomContextProvider 是用户自定义上下文提供者。
type CustomContextProvider struct {
	Title            string
	DisplayTitle     string
	Description      string
	RenderInlineAs   string
	Type             ContextProviderType
	LoadSubmenuItems func(args LoadSubmenuItemsArgs) ([]ContextSubmenuItem, error)
	GetContextItems  func(query string, extras ContextProviderExtras) ([]ContextItem, error)
}

// ContextSubmenuItem 是上下文子菜单条目。
type ContextSubmenuItem struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Icon        string `json:"icon,omitempty"`
	Metadata    any    `json:"metadata,omitempty"`
}

// ContextSubmenuItemWithProvider 带提供者标题的子菜单条目。
type ContextSubmenuItemWithProvider struct {
	ContextSubmenuItem
	ProviderTitle string `json:"providerTitle"`
}

// SiteIndexingConfig 是文档站点索引配置。
type SiteIndexingConfig struct {
	Title      string `json:"title"`
	StartURL   string `json:"startUrl"`
	MaxDepth   int    `json:"maxDepth,omitempty"`
	FaviconURL string `json:"faviconUrl,omitempty"`
	SourceFile string `json:"sourceFile,omitempty"`
}

// DocsIndexingDetails 是文档索引详情。
type DocsIndexingDetails struct {
	StartURL       string
	Config         SiteIndexingConfig
	IndexingStatus *IndexingStatus
	Chunks         []Chunk
}

// IContextProvider 是上下文提供者接口。
type IContextProvider interface {
	Description() ContextProviderDescription
	GetContextItems(ctx context.Context, query string, extras ContextProviderExtras) ([]ContextItem, error)
	LoadSubmenuItems(ctx context.Context, args LoadSubmenuItemsArgs) ([]ContextSubmenuItem, error)
	DeprecationMessage() *string
}

// CompactionReductionBucket 是一次压缩减少量的分桶名。
type CompactionReductionBucket string

const (
	CompactionReductionThresholdFloor CompactionReductionBucket = "threshold_floor"
	CompactionReductionLt50           CompactionReductionBucket = "lt_50"
	CompactionReduction50To79         CompactionReductionBucket = "50_79"
	CompactionReduction80To99         CompactionReductionBucket = "80_99"
	CompactionReductionGte100         CompactionReductionBucket = "gte_100"
)

// AgentUsageRow 是单个 agent 在会话内累计的用量。
type AgentUsageRow struct {
	AgentType        string  `json:"agentType,omitempty"`
	SessionID        string  `json:"sessionId,omitempty"`
	Cost             float64 `json:"cost"`
	PromptTokens     int     `json:"promptTokens"`
	CompletionTokens int     `json:"completionTokens"`
	Rounds           int     `json:"rounds"`
}

// ColdStartUsage 是会话首个请求的用量。
type ColdStartUsage struct {
	InputTokens      int `json:"inputTokens"`
	CachedTokens     int `json:"cachedTokens"`
	CacheWriteTokens int `json:"cacheWriteTokens"`
}

// CompactionUsage 是历史压缩的累计开销。
type CompactionUsage struct {
	Requests         int                               `json:"requests"`
	InputTokens      int                               `json:"inputTokens"`
	OutputTokens     int                               `json:"outputTokens"`
	CachedTokens     int                               `json:"cachedTokens"`
	CacheWriteTokens int                               `json:"cacheWriteTokens"`
	Cost             float64                           `json:"cost"`
	ReductionBuckets map[CompactionReductionBucket]int `json:"reductionBuckets,omitempty"`
}

// SessionUsage 是会话级累计用量与开销。
type SessionUsage struct {
	Usage
	TotalCost               float64          `json:"totalCost"`
	UnpricedRequests        int              `json:"unpricedRequests,omitempty"`
	UnreportedUsageRequests int              `json:"unreportedUsageRequests,omitempty"`
	ReportedUsageRequests   int              `json:"reportedUsageRequests,omitempty"`
	ColdStart               *ColdStartUsage  `json:"coldStart,omitempty"`
	Compaction              *CompactionUsage `json:"compaction,omitempty"`
	AgentRows               []AgentUsageRow  `json:"agentRows,omitempty"`
	SystemPromptRewrites    int              `json:"systemPromptRewrites,omitempty"`
}

// Session 是持久化的会话。
type Session struct {
	SessionID               string            `json:"sessionId"`
	Title                   string            `json:"title"`
	WorkspaceDirectory      string            `json:"workspaceDirectory"`
	History                 []ChatHistoryItem `json:"history"`
	Mode                    MessageModes      `json:"mode,omitempty"`
	ChatModelTitle          *string           `json:"chatModelTitle,omitempty"`
	Usage                   *SessionUsage     `json:"usage,omitempty"`
	Goal                    string            `json:"goal,omitempty"`
	OutputStyle             string            `json:"outputStyle,omitempty"`
	PromptProfile           string            `json:"promptProfile,omitempty"`
	FullMode                bool              `json:"fullMode,omitempty"`
	ParentSessionID         string            `json:"parentSessionId,omitempty"`
	SubagentType            string            `json:"subagentType,omitempty"`
	DelegationDepth         int               `json:"delegationDepth,omitempty"`
	PendingSubagentMessages []string          `json:"pendingSubagentMessages,omitempty"`
	ActiveTeam              string            `json:"activeTeam,omitempty"`
	TeamModelOverrides      map[string]string `json:"teamModelOverrides,omitempty"`
	TeamRuns                []TeamRunRecord   `json:"teamRuns,omitempty"`
	GoalState               *SessionGoalState `json:"goalState,omitempty"`
	ACPKernelID             string            `json:"acpKernelId,omitempty"`
	ACPSessionID            string            `json:"acpSessionId,omitempty"`
	// InstructionSourceHashes 记录会话里已注入过的指令源哈希，后续轮次只发增量。
	InstructionSourceHashes map[string]string `json:"instructionSourceHashes,omitempty"`
	InstructionSourcesSent  bool              `json:"instructionSourcesSent,omitempty"`
}

// SessionGoalPlanItem 是目标迭代里的待办项。
type SessionGoalPlanItem struct {
	ID      string `json:"id"`
	Content string `json:"content"`
	Status  string `json:"status"`
}

// SessionGoalIteration 是一次目标迭代的真实计划。
type SessionGoalIteration struct {
	Iteration int                   `json:"iteration"`
	Items     []SessionGoalPlanItem `json:"items"`
	UpdatedAt int64                 `json:"updatedAt"`
}

// SessionGoalVerification 是目标验证结果。
type SessionGoalVerification struct {
	Iteration   int    `json:"iteration"`
	Outcome     string `json:"outcome"`
	At          int64  `json:"at"`
	AnchorRowID *int   `json:"anchorRowId"`
	Reason      string `json:"reason,omitempty"`
}

// SessionGoalState 是持久化的目标生命周期。
type SessionGoalState struct {
	Objective          string                    `json:"objective"`
	Status             string                    `json:"status"`
	Iteration          int                       `json:"iteration"`
	TimeUsedSeconds    float64                   `json:"timeUsedSeconds"`
	ActiveRunStartedAt *int64                    `json:"activeRunStartedAtMs"`
	Verifications      []SessionGoalVerification `json:"verifications"`
	Iterations         []SessionGoalIteration    `json:"iterations"`
	CreatedAt          int64                     `json:"createdAt"`
	UpdatedAt          int64                     `json:"updatedAt"`
}

// TeamRunMode / TeamRunStatus / TeamMemberRunStatus / TeamTaskStatus 是团队运行状态枚举。
type (
	TeamRunMode         = string
	TeamRunStatus       = string
	TeamMemberRunStatus = string
	TeamTaskStatus      = string
)

// TeamRunMemberRecord 是团队成员一次运行的记录。
type TeamRunMemberRecord struct {
	Name              string `json:"name"`
	Model             string `json:"model,omitempty"`
	SubagentSessionID string `json:"subagentSessionId,omitempty"`
	Status            string `json:"status"`
	StartedAt         string `json:"startedAt,omitempty"`
	FinishedAt        string `json:"finishedAt,omitempty"`
	Error             string `json:"error,omitempty"`
	Report            string `json:"report,omitempty"`
}

// TeamBrief 是成员之间的简报。
type TeamBrief struct {
	BriefID   string `json:"briefId"`
	From      string `json:"from"`
	To        string `json:"to"`
	Type      string `json:"type"`
	Content   string `json:"content"`
	CreatedAt string `json:"createdAt"`
}

// TeamTask 是团队共享工作项。
type TeamTask struct {
	TaskID      string   `json:"taskId"`
	Subject     string   `json:"subject"`
	Description string   `json:"description,omitempty"`
	Status      string   `json:"status"`
	Owner       string   `json:"owner,omitempty"`
	DependsOn   []string `json:"dependsOn"`
	CreatedAt   string   `json:"createdAt"`
	UpdatedAt   string   `json:"updatedAt"`
	CompletedAt string   `json:"completedAt,omitempty"`
}

// TeamTaskView 是带阻塞标记的任务视图。
type TeamTaskView struct {
	TeamTask
	Blocked bool `json:"blocked"`
}

// TeamRunRecord 是一次团队运行的记录。
type TeamRunRecord struct {
	RunID       string                `json:"runId"`
	Team        string                `json:"team"`
	Goal        string                `json:"goal"`
	Mode        TeamRunMode           `json:"mode"`
	StartedAt   string                `json:"startedAt"`
	Status      TeamRunStatus         `json:"status"`
	Concurrency int                   `json:"concurrency,omitempty"`
	Members     []TeamRunMemberRecord `json:"members"`
	Briefs      []TeamBrief           `json:"briefs,omitempty"`
	Tasks       []TeamTask            `json:"tasks,omitempty"`
}

// BaseSessionMetadata 是会话列表里的元数据。
type BaseSessionMetadata struct {
	SessionID          string  `json:"sessionId"`
	Title              string  `json:"title"`
	DateCreated        string  `json:"dateCreated"`
	WorkspaceDirectory string  `json:"workspaceDirectory"`
	MessageCount       int     `json:"messageCount,omitempty"`
	Pinned             bool    `json:"pinned,omitempty"`
	Archived           bool    `json:"archived,omitempty"`
	Unread             bool    `json:"unread,omitempty"`
	ParentSessionID    string  `json:"parentSessionId,omitempty"`
	SubagentType       string  `json:"subagentType,omitempty"`
	ChatModelTitle     *string `json:"chatModelTitle,omitempty"`
}

// RangeInFile / Location / FileWithContents / Position / Range / FileEdit 是位置类型。
type RangeInFile struct {
	Filepath string `json:"filepath"`
	Range    Range  `json:"range"`
}

type Location struct {
	Filepath string   `json:"filepath"`
	Position Position `json:"position"`
}

type FileWithContents struct {
	Filepath string `json:"filepath"`
	Contents string `json:"contents"`
}

type Position struct {
	Line      int `json:"line"`
	Character int `json:"character"`
}

type Range struct {
	Start Position `json:"start"`
	End   Position `json:"end"`
}

type FileEdit struct {
	Filepath    string `json:"filepath"`
	Range       Range  `json:"range"`
	Replacement string `json:"replacement"`
}

// ChatMessageRole 是消息角色。
type ChatMessageRole = string

// MessagePart 是消息内容分片；Type 为 text/imageUrl/audio/attachment。
type MessagePart struct {
	Type       string         `json:"type"`
	Text       string         `json:"text,omitempty"`
	ImageURL   *ImageURLPart  `json:"imageUrl,omitempty"`
	Audio      *AudioPart     `json:"audio,omitempty"`
	Attachment *AttachmentRef `json:"attachment,omitempty"`
}

type ImageURLPart struct {
	URL string `json:"url"`
}

type AudioPart struct {
	Data   string `json:"data"`
	Format string `json:"format"`
}

// AttachmentRef 指向存放在会话外的附件内容。
type AttachmentRef struct {
	Kind string `json:"kind"`
	Ref  string `json:"ref,omitempty"`
	Path string `json:"path,omitempty"`
	Mime string `json:"mime"`
	Size int    `json:"size"`
	Name string `json:"name,omitempty"`
}

// MessageContent 对应 TS 的 string | MessagePart[]。
type MessageContent = any

// ToolCall 是模型发起的一次工具调用。
type ToolCall struct {
	ID       string           `json:"id"`
	Type     string           `json:"type"`
	Function ToolCallFunction `json:"function"`
}

type ToolCallFunction struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

// ToolCallDelta 是流式工具调用的增量分片。
type ToolCallDelta struct {
	ID       string            `json:"id,omitempty"`
	Index    *int              `json:"index,omitempty"`
	Type     string            `json:"type,omitempty"`
	Function *ToolCallFunction `json:"function,omitempty"`
}

// Usage 是 token 用量。
type Usage struct {
	CompletionTokens        int                     `json:"completionTokens"`
	PromptTokens            int                     `json:"promptTokens"`
	PromptTokensDetails     *PromptTokensDetail     `json:"promptTokensDetails,omitempty"`
	CompletionTokensDetails *CompletionTokensDetail `json:"completionTokensDetails,omitempty"`
}

type PromptTokensDetail struct {
	CachedTokens     int `json:"cachedTokens,omitempty"`
	CacheWriteTokens int `json:"cacheWriteTokens,omitempty"`
	AudioTokens      int `json:"audioTokens,omitempty"`
}

type CompletionTokensDetail struct {
	AcceptedPredictionTokens int `json:"acceptedPredictionTokens,omitempty"`
	ReasoningTokens          int `json:"reasoningTokens,omitempty"`
	RejectedPredictionTokens int `json:"rejectedPredictionTokens,omitempty"`
	AudioTokens              int `json:"audioTokens,omitempty"`
}

// ChatMessage 是聊天消息；Role 区分 user/assistant/thinking/system/tool。
// shortcut: TS 的 ChatMessage 联合展平为单一结构体；通过 Role 判别有效字段。
type ChatMessage struct {
	Role             string           `json:"role"`
	Content          MessageContent   `json:"content,omitempty"`
	ToolCallID       string           `json:"toolCallId,omitempty"`
	ToolCalls        []ToolCallDelta  `json:"toolCalls,omitempty"`
	Usage            *Usage           `json:"usage,omitempty"`
	Signature        string           `json:"signature,omitempty"`
	RedactedThinking string           `json:"redactedThinking,omitempty"`
	ReasoningDetails []map[string]any `json:"reasoning_details,omitempty"`
	Metadata         map[string]any   `json:"metadata,omitempty"`
}

// ContextItemId / ContextItemUri / ContextItem 是上下文条目。
type ContextItemID struct {
	ProviderTitle string `json:"providerTitle"`
	ItemID        string `json:"itemId"`
}

type ContextItemUriTypes = string

type ContextItemUri struct {
	Type  ContextItemUriTypes `json:"type"`
	Value string              `json:"value"`
}

type ContextItem struct {
	URI         *ContextItemUri `json:"uri,omitempty"`
	Content     string          `json:"content"`
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Icon        string          `json:"icon,omitempty"`
	Status      string          `json:"status,omitempty"`
	Editing     bool            `json:"editing,omitempty"`
	Editable    bool            `json:"editable,omitempty"`
	Hidden      bool            `json:"hidden,omitempty"`
}

type ContextItemWithID struct {
	ContextItem
	ID ContextItemID `json:"id"`
}

type InputModifiers struct {
	UseCodebase bool `json:"useCodebase"`
	NoContext   bool `json:"noContext"`
}

// SymbolWithRange 是带位置范围的符号。
type SymbolWithRange struct {
	RangeInFile
	Name    string `json:"name"`
	Type    string `json:"type"`
	Content string `json:"content"`
}

// FileSymbolMap 是文件到符号列表的映射。
type FileSymbolMap map[string][]SymbolWithRange

// PromptLog 是模型交互日志。
type PromptLog struct {
	ModelTitle    string `json:"modelTitle"`
	ModelProvider string `json:"modelProvider"`
	Prompt        string `json:"prompt"`
	Completion    string `json:"completion"`
}

// MessageModes / ToolStatus 是消息模式与工具状态。
type MessageModes = string
type ToolStatus = string

// McpUiResourceContents 是 MCP UI 资源内容。
type McpUiResourceContents struct {
	URI      string         `json:"uri,omitempty"`
	MimeType string         `json:"mimeType,omitempty"`
	Text     string         `json:"text,omitempty"`
	Meta     map[string]any `json:"_meta,omitempty"`
}

// McpUiState 是 MCP UI 状态。
type McpUiState struct {
	Content McpUiResourceContents `json:"content"`
}

// PermissionPreview 是审批提示里展示的预览片段。
type PermissionPreview struct {
	Type        string `json:"type"`
	Content     string `json:"content"`
	Color       string `json:"color,omitempty"`
	PaddingLeft int    `json:"paddingLeft,omitempty"`
}

// ToolCallState 记录一次工具调用的完整状态。
type ToolCallState struct {
	ToolCallID                 string              `json:"toolCallId"`
	ToolCall                   ToolCall            `json:"toolCall"`
	Status                     ToolStatus          `json:"status"`
	ParsedArgs                 any                 `json:"parsedArgs"`
	ProcessedArgs              map[string]any      `json:"processedArgs,omitempty"`
	Output                     []ContextItem       `json:"output,omitempty"`
	Tool                       *Tool               `json:"tool,omitempty"`
	McpUIState                 *McpUiState         `json:"mcpUiState,omitempty"`
	Policy                     ToolPolicy          `json:"policy,omitempty"`
	PermissionRequestID        string              `json:"permissionRequestId,omitempty"`
	PermissionPreview          []PermissionPreview `json:"permissionPreview,omitempty"`
	PermissionEscalationReason string              `json:"permissionEscalationReason,omitempty"`
	ChildToolCallStates        []ToolCallState     `json:"childToolCallStates,omitempty"`
}

// Reasoning 是思考过程状态。
type Reasoning struct {
	Active  bool   `json:"active"`
	Text    string `json:"text"`
	StartAt int64  `json:"startAt"`
	EndAt   *int64 `json:"endAt,omitempty"`
}

// CompactionCheckpoint 标记历史压缩边界。
type CompactionCheckpoint struct {
	Kind         string `json:"kind"`
	CompactionID string `json:"compactionId"`
}

// ChatHistoryItem 是历史里的一条记录。
type ChatHistoryItem struct {
	Message              ChatMessage           `json:"message"`
	ContextItems         []ContextItemWithID   `json:"contextItems"`
	Hidden               bool                  `json:"hidden,omitempty"`
	UserText             string                `json:"userText,omitempty"`
	EditorState          any                   `json:"editorState,omitempty"`
	Modifiers            *InputModifiers       `json:"modifiers,omitempty"`
	PromptLogs           []PromptLog           `json:"promptLogs,omitempty"`
	ToolCallStates       []ToolCallState       `json:"toolCallStates,omitempty"`
	IsGatheringContext   bool                  `json:"isGatheringContext,omitempty"`
	Reasoning            *Reasoning            `json:"reasoning,omitempty"`
	AppliedRules         []RuleMetadata        `json:"appliedRules,omitempty"`
	ConversationSummary  string                `json:"conversationSummary,omitempty"`
	CompactionCheckpoint *CompactionCheckpoint `json:"compactionCheckpoint,omitempty"`
	// MessageID 与 MessageTimestamp 是 transcript/store 附加在消息上的稳定身份与时间戳
	// （TS 里通过运行时附加属性挂在对象上）。
	MessageID        string `json:"messageId,omitempty"`
	MessageTimestamp string `json:"messageTimestamp,omitempty"`
}

// ToastType 是通知类型。
type ToastType = string

// LLMInteraction* 是模型交互日志事件。
type LLMInteractionBase struct {
	InteractionID string `json:"interactionId"`
	Timestamp     int64  `json:"timestamp"`
}

type LLMInteractionItem struct {
	LLMInteractionBase
	Kind            string             `json:"kind"`
	Messages        []ChatMessage      `json:"messages,omitempty"`
	Prompt          string             `json:"prompt,omitempty"`
	Prefix          string             `json:"prefix,omitempty"`
	Suffix          string             `json:"suffix,omitempty"`
	Options         *CompletionOptions `json:"options,omitempty"`
	Provider        string             `json:"provider,omitempty"`
	Chunk           string             `json:"chunk,omitempty"`
	Message         *ChatMessage       `json:"message,omitempty"`
	PromptTokens    int                `json:"promptTokens,omitempty"`
	GeneratedTokens int                `json:"generatedTokens,omitempty"`
	ThinkingTokens  int                `json:"thinkingTokens,omitempty"`
	Usage           *Usage             `json:"usage,omitempty"`
	Name            string             `json:"name,omitempty"`
	ErrorMessage    string             `json:"errorMessage,omitempty"`
}

// LLMInteractionItemDetails 是去掉 interactionId/timestamp 的事件。
type LLMInteractionItemDetails = LLMInteractionItem

// ILLMInteractionLog 记录单个交互事件。
type ILLMInteractionLog interface {
	LogItem(item LLMInteractionItemDetails)
}

// ILLMLogger 为每次交互创建日志。
type ILLMLogger interface {
	CreateInteractionLog() ILLMInteractionLog
}

// LLMOptions 是模型实例的配置。
type LLMOptions struct {
	Logger                       ILLMLogger                          `json:"-"`
	AutocompleteOptions          *TabAutocompleteOptions             `json:"autocompleteOptions,omitempty"`
	CompletionOptions            *CompletionOptions                  `json:"completionOptions,omitempty"`
	RequestOptions               *RequestOptions                     `json:"requestOptions,omitempty"`
	PromptTemplates              map[string]PromptTemplate           `json:"promptTemplates,omitempty"`
	TemplateMessages             func(messages []ChatMessage) string `json:"-"`
	LLMRequestHook               func(model, prompt string) any      `json:"-"`
	EnvSecretLocations           map[string]string                   `json:"envSecretLocations,omitempty"`
	OnPremProxyURL               *string                             `json:"onPremProxyUrl,omitempty"`
	CacheBehavior                *CacheBehavior                      `json:"cacheBehavior,omitempty"`
	Capabilities                 *ModelCapability                    `json:"capabilities,omitempty"`
	Env                          map[string]any                      `json:"env,omitempty"`
	Model                        string                              `json:"model"`
	Title                        string                              `json:"title,omitempty"`
	UniqueID                     string                              `json:"uniqueId,omitempty"`
	BaseAgentSystemMessage       string                              `json:"baseAgentSystemMessage,omitempty"`
	BasePlanSystemMessage        string                              `json:"basePlanSystemMessage,omitempty"`
	BaseChatSystemMessage        string                              `json:"baseChatSystemMessage,omitempty"`
	Template                     TemplateType                        `json:"template,omitempty"`
	APIKey                       string                              `json:"apiKey,omitempty"`
	APIKeyLocation               string                              `json:"apiKeyLocation,omitempty"`
	APIBase                      string                              `json:"apiBase,omitempty"`
	AIGatewaySlug                string                              `json:"aiGatewaySlug,omitempty"`
	EmbeddingID                  string                              `json:"embeddingId,omitempty"`
	AccountID                    string                              `json:"accountId,omitempty"`
	Deployment                   string                              `json:"deployment,omitempty"`
	APIVersion                   string                              `json:"apiVersion,omitempty"`
	APIType                      string                              `json:"apiType,omitempty"`
	Profile                      string                              `json:"profile,omitempty"`
	ModelARN                     string                              `json:"modelArn,omitempty"`
	AccessKeyID                  string                              `json:"accessKeyId,omitempty"`
	SecretAccessKey              string                              `json:"secretAccessKey,omitempty"`
	Region                       string                              `json:"region,omitempty"`
	ProjectID                    string                              `json:"projectId,omitempty"`
	DeploymentID                 string                              `json:"deploymentId,omitempty"`
	SourceFile                   string                              `json:"sourceFile,omitempty"`
	Roles                        []ModelRole                         `json:"roles,omitempty"`
	ToolOverrides                []ToolOverride                      `json:"toolOverrides,omitempty"`
	ContextLength                int                                 `json:"contextLength,omitempty"`
	MaxStopWords                 int                                 `json:"maxStopWords,omitempty"`
	MaxEmbeddingChunkSize        int                                 `json:"maxEmbeddingChunkSize,omitempty"`
	MaxEmbeddingBatchSize        int                                 `json:"maxEmbeddingBatchSize,omitempty"`
	UseLegacyCompletionsEndpoint bool                                `json:"useLegacyCompletionsEndpoint,omitempty"`
	UseResponsesAPI              bool                                `json:"useResponsesApi,omitempty"`
	StreamOptions                bool                                `json:"streamOptions,omitempty"`
	IsFromAutoDetect             bool                                `json:"isFromAutoDetect,omitempty"`
}

// CustomLLM 是用户自定义模型回调集合。
type CustomLLM struct {
	Options          LLMOptions
	StreamCompletion func(prompt string, options CompletionOptions, doFetch FetchFunction) (<-chan string, error)
	StreamChat       func(messages []ChatMessage, options CompletionOptions, doFetch FetchFunction) (<-chan any, error)
	ListModels       func(doFetch FetchFunction) ([]string, error)
}

// DiffType / DiffObject / DiffLine / DiffChar 是差异渲染类型。
type DiffType = string

type DiffObject struct {
	Type DiffType `json:"type"`
}

type DiffLine struct {
	DiffObject
	Line string `json:"line"`
}

type DiffChar struct {
	DiffObject
	Char               string `json:"char"`
	OldIndex           *int   `json:"oldIndex,omitempty"`
	NewIndex           *int   `json:"newIndex,omitempty"`
	OldCharIndexInLine *int   `json:"oldCharIndexInLine,omitempty"`
	NewCharIndexInLine *int   `json:"newCharIndexInLine,omitempty"`
	OldLineIndex       *int   `json:"oldLineIndex,omitempty"`
	NewLineIndex       *int   `json:"newLineIndex,omitempty"`
}

// Problem 是 IDE 诊断问题。
type Problem struct {
	Filepath string `json:"filepath"`
	Range    Range  `json:"range"`
	Message  string `json:"message"`
}

// Thread 是 IDE 调试线程。
type Thread struct {
	Name string `json:"name"`
	ID   int    `json:"id"`
}

type IdeType = string

// IdeInfo 是 IDE 信息。
type IdeInfo struct {
	IdeType          IdeType `json:"ideType"`
	Name             string  `json:"name"`
	Version          string  `json:"version"`
	RemoteName       string  `json:"remoteName"`
	ExtensionVersion string  `json:"extensionVersion"`
	IsPrerelease     bool    `json:"isPrerelease"`
}

// BranchAndDir / IndexTag 是分支与目录标识。
type BranchAndDir struct {
	Branch    string `json:"branch"`
	Directory string `json:"directory"`
}

type IndexTag struct {
	BranchAndDir
	ArtifactID string `json:"artifactId"`
}

// FileType 是文件类型枚举。
type FileType int

const (
	FileTypeUnkown       FileType = 0
	FileTypeFile         FileType = 1
	FileTypeDirectory    FileType = 2
	FileTypeSymbolicLink FileType = 64
)

// IdeSettings 是 IDE 设置。
type IdeSettings struct {
	UserToken                 string `json:"userToken"`
	ContinueTestEnvironment   string `json:"continueTestEnvironment"`
	PauseCodebaseIndexOnStart bool   `json:"pauseCodebaseIndexOnStart"`
}

// FileStats 是文件统计信息。
type FileStats struct {
	Size         int64 `json:"size"`
	LastModified int64 `json:"lastModified"`
}

// FileStatsMap 是路径到统计信息的映射。
type FileStatsMap map[string]FileStats

// IDE 是宿主 IDE 抽象。
type IDE interface {
	GetIdeInfo(ctx context.Context) (IdeInfo, error)
	GetIdeSettings(ctx context.Context) (IdeSettings, error)
	GetDiff(ctx context.Context, includeUnstaged bool) ([]string, error)
	GetClipboardContent(ctx context.Context) (ClipboardContent, error)
	IsTelemetryEnabled(ctx context.Context) (bool, error)
	IsWorkspaceRemote(ctx context.Context) (bool, error)
	GetUniqueID(ctx context.Context) (string, error)
	GetTerminalContents(ctx context.Context) (string, error)
	GetDebugLocals(ctx context.Context, threadIndex int) (string, error)
	GetTopLevelCallStackSources(ctx context.Context, threadIndex, stackDepth int) ([]string, error)
	GetAvailableThreads(ctx context.Context) ([]Thread, error)
	GetWorkspaceDirs(ctx context.Context) ([]string, error)
	FileExists(ctx context.Context, fileURI string) (bool, error)
	WriteFile(ctx context.Context, path, contents string) error
	RemoveFile(ctx context.Context, path string) error
	ShowVirtualFile(ctx context.Context, title, contents string) error
	OpenFile(ctx context.Context, path string) error
	OpenURL(ctx context.Context, url string) error
	RunCommand(ctx context.Context, command string, options *TerminalOptions) error
	SaveFile(ctx context.Context, fileURI string) error
	ReadFile(ctx context.Context, fileURI string) (string, error)
	ReadRangeInFile(ctx context.Context, fileURI string, rng Range) (string, error)
	ShowLines(ctx context.Context, fileURI string, startLine, endLine int) error
	GetOpenFiles(ctx context.Context) ([]string, error)
	GetCurrentFile(ctx context.Context) (*CurrentFile, error)
	GetPinnedFiles(ctx context.Context) ([]string, error)
	GetSearchResults(ctx context.Context, query string, maxResults int) (string, error)
	GetFileResults(ctx context.Context, pattern string, maxResults int) ([]string, error)
	Subprocess(ctx context.Context, command, cwd string) ([2]string, error)
	GetProblems(ctx context.Context, fileURI string) ([]Problem, error)
	GetBranch(ctx context.Context, dir string) (string, error)
	GetTags(ctx context.Context, artifactID string) ([]IndexTag, error)
	GetRepoName(ctx context.Context, dir string) (string, error)
	ShowToast(ctx context.Context, toastType ToastType, message string, otherParams ...any) (any, error)
	GetGitRootPath(ctx context.Context, dir string) (string, error)
	ListDir(ctx context.Context, dir string) ([][2]any, error)
	GetFileStats(ctx context.Context, files []string) (FileStatsMap, error)
	ReadSecrets(ctx context.Context, keys []string) (map[string]string, error)
	WriteSecrets(ctx context.Context, secrets map[string]string) error
	GotoDefinition(ctx context.Context, location Location) ([]RangeInFile, error)
	GotoTypeDefinition(ctx context.Context, location Location) ([]RangeInFile, error)
	GetSignatureHelp(ctx context.Context, location Location) (*SignatureHelp, error)
	GetReferences(ctx context.Context, location Location) ([]RangeInFile, error)
	GetDocumentSymbols(ctx context.Context, textDocumentIdentifier string) ([]DocumentSymbol, error)
	OnDidChangeActiveTextEditor(callback func(fileURI string))
}

// ClipboardContent 是剪贴板文本与时间。
type ClipboardContent struct {
	Text     string `json:"text"`
	CopiedAt string `json:"copiedAt"`
}

// CurrentFile 是当前打开文件的信息。
type CurrentFile struct {
	IsUntitled bool   `json:"isUntitled"`
	Path       string `json:"path"`
	Contents   string `json:"contents"`
}

// TntSDK 是斜杠命令执行时拿到的 SDK。
type TntSDK struct {
	IDE               IDE
	LLM               ILLM
	AddContextItem    func(item ContextItemWithID)
	History           []ChatMessage
	Input             string
	Params            map[string]any
	ContextItems      []ContextItemWithID
	SelectedCode      []RangeInFile
	Config            TntConfig
	Fetch             FetchFunction
	CompletionOptions *LLMFullCompletionOptions
	AbortController   any
}

// SlashCommandDescription / SlashCommand / SlashCommandWithSource 是斜杠命令描述。
type SlashCommandDescription struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Prompt      string         `json:"prompt,omitempty"`
	Params      map[string]any `json:"params,omitempty"`
}

type SlashCommand struct {
	SlashCommandDescription
	Run func(ctx context.Context, sdk TntSDK) (<-chan *string, error)
}

type SlashCommandWithSource struct {
	SlashCommandDescription
	Run                   func(ctx context.Context, sdk TntSDK) (<-chan *string, error)
	Source                SlashCommandSource `json:"source"`
	SourceFile            string             `json:"sourceFile,omitempty"`
	Slug                  string             `json:"slug,omitempty"`
	OverrideSystemMessage string             `json:"overrideSystemMessage,omitempty"`
}

type SlashCommandSource = string

type SlashCommandDescWithSource struct {
	SlashCommandDescription
	Source        SlashCommandSource `json:"source"`
	SourceFile    string             `json:"sourceFile,omitempty"`
	Slug          string             `json:"slug,omitempty"`
	MCPServerName string             `json:"mcpServerName,omitempty"`
	MCPArgs       MCPPromptArgs      `json:"mcpArgs,omitempty"`
}

type StepName = string
type ContextProviderName = string
type TemplateType = string

// RequestOptions 是 HTTP 请求选项。
type RequestOptions struct {
	Timeout             int                       `json:"timeout,omitempty"`
	VerifySSL           *bool                     `json:"verifySsl,omitempty"`
	CABundlePath        any                       `json:"caBundlePath,omitempty"`
	Proxy               string                    `json:"proxy,omitempty"`
	Headers             map[string]string         `json:"headers,omitempty"`
	ExtraBodyProperties map[string]any            `json:"extraBodyProperties,omitempty"`
	NoProxy             []string                  `json:"noProxy,omitempty"`
	ClientCertificate   *ClientCertificateOptions `json:"clientCertificate,omitempty"`
}

// CacheBehavior 控制提示词缓存。
type CacheBehavior struct {
	CacheSystemMessage *bool `json:"cacheSystemMessage,omitempty"`
	CacheConversation  *bool `json:"cacheConversation,omitempty"`
}

// ClientCertificateOptions 是客户端证书配置。
type ClientCertificateOptions struct {
	Cert       string `json:"cert"`
	Key        string `json:"key"`
	Passphrase string `json:"passphrase,omitempty"`
}

// StepWithParams 是带参数的步骤。
type StepWithParams struct {
	Name   StepName       `json:"name"`
	Params map[string]any `json:"params"`
}

// ContextProviderWithParams 是带参数的上下文提供者配置。
type ContextProviderWithParams struct {
	Name   ContextProviderName `json:"name"`
	Params map[string]any      `json:"params"`
}

// CustomCommand 是自定义命令。
type CustomCommand struct {
	Name        string `json:"name"`
	Prompt      string `json:"prompt"`
	Description string `json:"description,omitempty"`
	SourceFile  string `json:"sourceFile,omitempty"`
}

// Prediction 是预测输出。
type Prediction struct {
	Type    string `json:"type"`
	Content any    `json:"content"`
}

// ToolExtras 是工具执行的上下文环境。
type ToolExtras struct {
	IDE             IDE
	LLM             ILLM
	Fetch           FetchFunction
	Tool            Tool
	ToolCallID      string
	OnPartialOutput func(toolCallID string, contextItems []ContextItem)
	Config          TntConfig
	CodeBaseIndexer any
}

// McpToolMeta 是 MCP 工具元信息。
type McpToolMeta struct {
	UI             *McpToolMetaUI `json:"ui,omitempty"`
	ResourceURIKey string         `json:"ui/resourceUri,omitempty"`
}

type McpToolMetaUI struct {
	ResourceURI string `json:"resourceUri,omitempty"`
}

// ToolFunction 是工具的函数描述。
type ToolFunction struct {
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	Parameters  map[string]any `json:"parameters,omitempty"`
	Strict      *bool          `json:"strict,omitempty"`
}

// ToolSystemMessageDescription 是工具系统消息描述。
type ToolSystemMessageDescription struct {
	Prefix      string `json:"prefix"`
	ExampleArgs []any  `json:"exampleArgs,omitempty"`
}

// Tool 是工具定义。
type Tool struct {
	Type                     string                                                                           `json:"type"`
	Function                 ToolFunction                                                                     `json:"function"`
	DisplayTitle             string                                                                           `json:"displayTitle"`
	WouldLikeTo              string                                                                           `json:"wouldLikeTo,omitempty"`
	IsCurrently              string                                                                           `json:"isCurrently,omitempty"`
	HasAlready               string                                                                           `json:"hasAlready,omitempty"`
	Readonly                 bool                                                                             `json:"readonly"`
	IsInstant                bool                                                                             `json:"isInstant,omitempty"`
	URI                      string                                                                           `json:"uri,omitempty"`
	FaviconURL               string                                                                           `json:"faviconUrl,omitempty"`
	Group                    string                                                                           `json:"group"`
	OriginalFunctionName     string                                                                           `json:"originalFunctionName,omitempty"`
	SystemMessageDescription *ToolSystemMessageDescription                                                    `json:"systemMessageDescription,omitempty"`
	DefaultToolPolicy        ToolPolicy                                                                       `json:"defaultToolPolicy,omitempty"`
	ToolCallIcon             string                                                                           `json:"toolCallIcon,omitempty"`
	PreprocessArgs           func(ctx context.Context, args map[string]any, ide IDE) (map[string]any, error)  `json:"-"`
	EvaluateToolCallPolicy   func(basePolicy ToolPolicy, parsedArgs, processedArgs map[string]any) ToolPolicy `json:"-"`
	McpMeta                  *McpToolMeta                                                                     `json:"mcpMeta,omitempty"`
}

// ToolOverride 覆盖内置工具提示词。
type ToolOverride struct {
	Name          string  `json:"name"`
	Description   string  `json:"description,omitempty"`
	SystemMessage *string `json:"systemMessage,omitempty"`
}

// ToolChoice 是强制工具选择。
type ToolChoice struct {
	Type     string             `json:"type"`
	Function ToolChoiceFunction `json:"function"`
}

type ToolChoiceFunction struct {
	Name string `json:"name"`
}

// ConfigDependentToolParams 是构造工具时的配置参数。
type ConfigDependentToolParams struct {
	Rules                   []RuleWithSource
	EnableExperimentalTools bool
	IsRemote                bool
	ModelName               string
	IDE                     IDE
}

// GetTool 按参数构造工具。
type GetTool func(params ConfigDependentToolParams) (Tool, error)

// OpenAIRequestOptions 是仅官方 OpenAI 接受的请求选项。
type OpenAIRequestOptions struct {
	Store          *bool  `json:"store,omitempty"`
	PromptCacheKey string `json:"promptCacheKey,omitempty"`
	ServiceTier    string `json:"serviceTier,omitempty"`
}

// BaseCompletionOptions 是补全参数。
type BaseCompletionOptions struct {
	Temperature           *float64              `json:"temperature,omitempty"`
	TopP                  *float64              `json:"topP,omitempty"`
	TopK                  *float64              `json:"topK,omitempty"`
	MinP                  *float64              `json:"minP,omitempty"`
	PresencePenalty       *float64              `json:"presencePenalty,omitempty"`
	FrequencyPenalty      *float64              `json:"frequencyPenalty,omitempty"`
	Mirostat              *int                  `json:"mirostat,omitempty"`
	Stop                  []string              `json:"stop,omitempty"`
	MaxTokens             *int                  `json:"maxTokens,omitempty"`
	NumThreads            *int                  `json:"numThreads,omitempty"`
	UseMmap               *bool                 `json:"useMmap,omitempty"`
	KeepAlive             *int                  `json:"keepAlive,omitempty"`
	NumGpu                *int                  `json:"numGpu,omitempty"`
	Raw                   *bool                 `json:"raw,omitempty"`
	Stream                *bool                 `json:"stream,omitempty"`
	Prediction            *Prediction           `json:"prediction,omitempty"`
	Tools                 []Tool                `json:"tools,omitempty"`
	ToolChoice            *ToolChoice           `json:"toolChoice,omitempty"`
	Reasoning             *bool                 `json:"reasoning,omitempty"`
	ReasoningBudgetTokens *int                  `json:"reasoningBudgetTokens,omitempty"`
	ReasoningEffort       ReasoningEffort       `json:"reasoningEffort,omitempty"`
	ResponseFormat        any                   `json:"responseFormat,omitempty"`
	ContextManagement     *bool                 `json:"contextManagement,omitempty"`
	OpenAIRequestOptions  *OpenAIRequestOptions `json:"openaiRequestOptions,omitempty"`
	PromptCaching         *bool                 `json:"promptCaching,omitempty"`
}

// ReasoningEffort 是推理强度。
type ReasoningEffort = string

// CompletionOptions 是带模型的补全参数。
type CompletionOptions struct {
	BaseCompletionOptions
	Model string `json:"model"`
}

// LLMFullCompletionOptions 是完整补全参数。
type LLMFullCompletionOptions struct {
	BaseCompletionOptions
	Log   *bool  `json:"log,omitempty"`
	Model string `json:"model,omitempty"`
}

// ModelCapability 是模型能力声明。
type ModelCapability struct {
	UploadImage *bool `json:"uploadImage,omitempty"`
	Tools       *bool `json:"tools,omitempty"`
	NextEdit    *bool `json:"nextEdit,omitempty"`
}

// ModelDescription 是模型描述。
type ModelDescription struct {
	Title                  string                   `json:"title"`
	Provider               string                   `json:"provider"`
	UnderlyingProviderName string                   `json:"underlyingProviderName"`
	Model                  string                   `json:"model"`
	APIKey                 string                   `json:"apiKey,omitempty"`
	HasAPIKey              *bool                    `json:"hasApiKey,omitempty"`
	APIBase                string                   `json:"apiBase,omitempty"`
	APIKeyLocation         string                   `json:"apiKeyLocation,omitempty"`
	EnvSecretLocations     map[string]string        `json:"envSecretLocations,omitempty"`
	OnPremProxyURL         *string                  `json:"onPremProxyUrl,omitempty"`
	ContextLength          int                      `json:"contextLength,omitempty"`
	MaxStopWords           int                      `json:"maxStopWords,omitempty"`
	Template               TemplateType             `json:"template,omitempty"`
	CompletionOptions      *BaseCompletionOptions   `json:"completionOptions,omitempty"`
	BaseAgentSystemMessage string                   `json:"baseAgentSystemMessage,omitempty"`
	BasePlanSystemMessage  string                   `json:"basePlanSystemMessage,omitempty"`
	BaseChatSystemMessage  string                   `json:"baseChatSystemMessage,omitempty"`
	RequestOptions         *RequestOptions          `json:"requestOptions,omitempty"`
	PromptTemplates        map[string]string        `json:"promptTemplates,omitempty"`
	CacheBehavior          *CacheBehavior           `json:"cacheBehavior,omitempty"`
	Capabilities           *ModelCapability         `json:"capabilities,omitempty"`
	Roles                  []ModelRole              `json:"roles,omitempty"`
	ConfigurationStatus    LLMConfigurationStatuses `json:"configurationStatus,omitempty"`
	SourceFile             string                   `json:"sourceFile,omitempty"`
	IsFromAutoDetect       bool                     `json:"isFromAutoDetect,omitempty"`
	ToolOverrides          []ToolOverride           `json:"toolOverrides,omitempty"`
}

// JSONEmbedOptions 是嵌入模型选项。
type JSONEmbedOptions struct {
	APIBase               string          `json:"apiBase,omitempty"`
	APIKey                string          `json:"apiKey,omitempty"`
	Model                 string          `json:"model,omitempty"`
	Deployment            string          `json:"deployment,omitempty"`
	APIType               string          `json:"apiType,omitempty"`
	APIVersion            string          `json:"apiVersion,omitempty"`
	RequestOptions        *RequestOptions `json:"requestOptions,omitempty"`
	MaxEmbeddingChunkSize int             `json:"maxEmbeddingChunkSize,omitempty"`
	MaxEmbeddingBatchSize int             `json:"maxEmbeddingBatchSize,omitempty"`
	Profile               string          `json:"profile,omitempty"`
	Region                string          `json:"region,omitempty"`
	ProjectID             string          `json:"projectId,omitempty"`
}

// EmbeddingsProviderDescription 描述嵌入提供者。
type EmbeddingsProviderDescription struct {
	JSONEmbedOptions
	Provider string `json:"provider"`
}

// RerankerDescription 描述重排器。
type RerankerDescription struct {
	Name   string         `json:"name"`
	Params map[string]any `json:"params,omitempty"`
}

// TabAutocompleteOptions 是 Tab 自动补全选项。
type TabAutocompleteOptions struct {
	ExperimentalIncludeClipboard              any      `json:"experimental_includeClipboard"`
	ExperimentalIncludeRecentlyVisitedRanges  any      `json:"experimental_includeRecentlyVisitedRanges"`
	ExperimentalIncludeRecentlyEditedRanges   any      `json:"experimental_includeRecentlyEditedRanges"`
	ExperimentalIncludeDiff                   any      `json:"experimental_includeDiff"`
	Transform                                 *bool    `json:"transform,omitempty"`
	UseImports                                *bool    `json:"useImports,omitempty"`
	ShowWhateverWeHaveAtXMs                   *int     `json:"showWhateverWeHaveAtXMs,omitempty"`
	Template                                  string   `json:"template,omitempty"`
	MultilineCompletions                      string   `json:"multilineCompletions"`
	DisableInFiles                            []string `json:"disableInFiles,omitempty"`
	MaxPromptTokens                           int      `json:"maxPromptTokens"`
	DebounceDelay                             int      `json:"debounceDelay"`
	ModelTimeout                              int      `json:"modelTimeout"`
	MaxSuffixPercentage                       float64  `json:"maxSuffixPercentage"`
	PrefixPercentage                          float64  `json:"prefixPercentage"`
	SlidingWindowPrefixPercentage             float64  `json:"slidingWindowPrefixPercentage"`
	SlidingWindowSize                         int      `json:"slidingWindowSize"`
	Disable                                   bool     `json:"disable"`
	UseCache                                  bool     `json:"useCache"`
	OnlyMyCode                                bool     `json:"onlyMyCode"`
	UseRecentlyEdited                         bool     `json:"useRecentlyEdited"`
	UseRecentlyOpened                         bool     `json:"useRecentlyOpened"`
	ExperimentalEnableStaticContextualization bool     `json:"experimental_enableStaticContextualization"`
}

// TransportOptions 是 MCP 传输配置；Type 为 stdio/websocket/sse/streamable-http。
type TransportOptions struct {
	Type           string            `json:"type"`
	Command        string            `json:"command,omitempty"`
	Args           []string          `json:"args,omitempty"`
	Env            map[string]string `json:"env,omitempty"`
	Cwd            string            `json:"cwd,omitempty"`
	URL            string            `json:"url,omitempty"`
	RequestOptions *RequestOptions   `json:"requestOptions,omitempty"`
	APIKey         string            `json:"apiKey,omitempty"`
	ID             string            `json:"id,omitempty"`
	Name           string            `json:"name,omitempty"`
	FaviconURL     string            `json:"faviconUrl,omitempty"`
	Timeout        int               `json:"timeout,omitempty"`
	SourceFile     string            `json:"sourceFile,omitempty"`
}

type MCPConnectionStatus = string

// MCPPromptArgs 是 MCP 提示词参数。
type MCPPromptArg struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Required    bool   `json:"required,omitempty"`
}

type MCPPromptArgs = []MCPPromptArg

// MCPPrompt 是 MCP 提示词。
type MCPPrompt struct {
	Name        string        `json:"name"`
	Description string        `json:"description,omitempty"`
	Arguments   MCPPromptArgs `json:"arguments,omitempty"`
}

// MCPResource / MCPResourceTemplate 是 MCP 资源。
type MCPResource struct {
	Name        string `json:"name"`
	URI         string `json:"uri"`
	Description string `json:"description,omitempty"`
	MimeType    string `json:"mimeType,omitempty"`
}

type MCPResourceTemplate struct {
	URITemplate string `json:"uriTemplate"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	MimeType    string `json:"mimeType,omitempty"`
}

// MCPTool 是 MCP 服务端工具。
type MCPTool struct {
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	InputSchema MCPInputSchema `json:"inputSchema"`
	Annotations map[string]any `json:"annotations,omitempty"`
	Meta        map[string]any `json:"_meta,omitempty"`
}

type MCPInputSchema struct {
	Type       string         `json:"type"`
	Properties map[string]any `json:"properties,omitempty"`
}

// MCPServerStatus 是 MCP 服务器状态。
type MCPServerStatus struct {
	TransportOptions
	Status              MCPConnectionStatus   `json:"status"`
	Errors              []string              `json:"errors"`
	Infos               []string              `json:"infos"`
	IsProtectedResource bool                  `json:"isProtectedResource"`
	Prompts             []MCPPrompt           `json:"prompts"`
	Tools               []MCPTool             `json:"tools"`
	Resources           []MCPResource         `json:"resources"`
	ResourceTemplates   []MCPResourceTemplate `json:"resourceTemplates"`
}

// TntUIConfig 是 UI 配置。
type TntUIConfig struct {
	CodeBlockToolbarPosition   string `json:"codeBlockToolbarPosition,omitempty"`
	FontSize                   int    `json:"fontSize,omitempty"`
	DisplayRawMarkdown         bool   `json:"displayRawMarkdown,omitempty"`
	ShowChatScrollbar          bool   `json:"showChatScrollbar,omitempty"`
	CodeWrap                   bool   `json:"codeWrap,omitempty"`
	ShowSessionTabs            bool   `json:"showSessionTabs,omitempty"`
	ContinueAfterToolRejection bool   `json:"continueAfterToolRejection,omitempty"`
}

// ContextMenuConfig 是右键菜单提示词配置。
type ContextMenuConfig struct {
	Comment    string `json:"comment,omitempty"`
	Docstring  string `json:"docstring,omitempty"`
	Fix        string `json:"fix,omitempty"`
	Optimize   string `json:"optimize,omitempty"`
	FixGrammar string `json:"fixGrammar,omitempty"`
}

// ExperimentalModelRoles 是实验性角色模型配置。
type ExperimentalModelRoles struct {
	RepoMapFileSelection string `json:"repoMapFileSelection,omitempty"`
	InlineEdit           string `json:"inlineEdit,omitempty"`
	ApplyCodeBlock       string `json:"applyCodeBlock,omitempty"`
}

// ExperimentalMCPOptions 是实验性 MCP 服务器配置。
type ExperimentalMCPOptions struct {
	Transport  TransportOptions `json:"transport"`
	FaviconURL string           `json:"faviconUrl,omitempty"`
	Timeout    int              `json:"timeout,omitempty"`
}

type ApplyStateStatus = string

// ApplyState 是应用差异的状态。
type ApplyState struct {
	StreamID            string           `json:"streamId"`
	Status              ApplyStateStatus `json:"status,omitempty"`
	NumDiffs            int              `json:"numDiffs,omitempty"`
	Filepath            string           `json:"filepath,omitempty"`
	FileContent         string           `json:"fileContent,omitempty"`
	OriginalFileContent string           `json:"originalFileContent,omitempty"`
	ToolCallID          string           `json:"toolCallId,omitempty"`
	AutoFormattingDiff  string           `json:"autoFormattingDiff,omitempty"`
}

type StreamDiffLinesType = string

// StreamDiffLinesOptions 是流式修改差异的选项。
type StreamDiffLinesOptions struct {
	Type                        StreamDiffLinesType `json:"type"`
	Prefix                      string              `json:"prefix"`
	Highlighted                 string              `json:"highlighted"`
	Suffix                      string              `json:"suffix"`
	Input                       string              `json:"input"`
	Language                    string              `json:"language,omitempty"`
	ModelTitle                  string              `json:"modelTitle,omitempty"`
	IncludeRulesInSystemMessage bool                `json:"includeRulesInSystemMessage"`
	FileURI                     string              `json:"fileUri,omitempty"`
	NewCode                     string              `json:"newCode,omitempty"`
}

// RangeInFileWithContents 是带内容的位置范围。
type RangeInFileWithContents struct {
	Filepath string `json:"filepath"`
	Range    Range  `json:"range"`
	Contents string `json:"contents"`
}

// HighlightedCodePayload 等是 IDE 侧载荷。
type HighlightedCodePayload struct {
	RangeInFileWithContents RangeInFileWithContents `json:"rangeInFileWithContents"`
	Prompt                  string                  `json:"prompt,omitempty"`
	ShouldRun               *bool                   `json:"shouldRun,omitempty"`
}

type AcceptOrRejectDiffPayload struct {
	Filepath string `json:"filepath,omitempty"`
	StreamID string `json:"streamId,omitempty"`
}

type ShowFilePayload struct {
	Filepath string `json:"filepath"`
}

type ApplyToFilePayload struct {
	StreamID           string `json:"streamId"`
	Filepath           string `json:"filepath,omitempty"`
	Text               string `json:"text"`
	ToolCallID         string `json:"toolCallId,omitempty"`
	IsSearchAndReplace bool   `json:"isSearchAndReplace,omitempty"`
}

// RangeInFileWithNextEditInfo 是下一次编辑的位置信息。
type RangeInFileWithNextEditInfo struct {
	Filepath           string   `json:"filepath"`
	Range              Range    `json:"range"`
	FileContents       string   `json:"fileContents"`
	FileContentsBefore string   `json:"fileContentsBefore"`
	EditText           string   `json:"editText"`
	AfterCursorPos     Position `json:"afterCursorPos"`
	BeforeCursorPos    Position `json:"beforeCursorPos"`
	WorkspaceDir       string   `json:"workspaceDir"`
}

// SignatureHelp 是 LSP 签名帮助。
type SignatureHelp struct {
	Signatures      []SignatureInformation `json:"signatures"`
	ActiveSignature int                    `json:"activeSignature"`
	ActiveParameter int                    `json:"activeParameter"`
}

type SignatureInformation struct {
	Label           string                 `json:"label"`
	Parameters      []ParameterInformation `json:"parameters"`
	ActiveParameter *int                   `json:"activeParameter,omitempty"`
}

type ParameterInformation struct {
	Label any `json:"label"`
}

// QuickActionConfig 是 Code Lens 快捷动作配置。
type QuickActionConfig struct {
	Title      string `json:"title"`
	Prompt     string `json:"prompt"`
	SendToChat bool   `json:"sendToChat"`
}

// DefaultContextProvider 是默认上下文提供者配置。
type DefaultContextProvider struct {
	ContextProviderWithParams
	Query string `json:"query,omitempty"`
}

// ExperimentalConfig 是实验性配置。
type ExperimentalConfig struct {
	ContextMenuPrompts            *ContextMenuConfig       `json:"contextMenuPrompts,omitempty"`
	ModelRoles                    *ExperimentalModelRoles  `json:"modelRoles,omitempty"`
	PromptPath                    string                   `json:"promptPath,omitempty"`
	DefaultContext                []DefaultContextProvider `json:"defaultContext,omitempty"`
	QuickActions                  []QuickActionConfig      `json:"quickActions,omitempty"`
	ModelContextProtocolServers   []ExperimentalMCPOptions `json:"modelContextProtocolServers,omitempty"`
	EnableExperimentalTools       bool                     `json:"enableExperimentalTools,omitempty"`
	CodeMode                      bool                     `json:"codeMode,omitempty"`
	OnlyUseSystemMessageTools     bool                     `json:"onlyUseSystemMessageTools,omitempty"`
	ReadResponseTTS               bool                     `json:"readResponseTTS,omitempty"`
	UseChromiumForDocsCrawling    bool                     `json:"useChromiumForDocsCrawling,omitempty"`
	UseCurrentFileAsContext       bool                     `json:"useCurrentFileAsContext,omitempty"`
	CodebaseToolCallingOnly       bool                     `json:"codebaseToolCallingOnly,omitempty"`
	EnableStaticContextualization bool                     `json:"enableStaticContextualization,omitempty"`
}

// AnalyticsConfig 是分析配置。
type AnalyticsConfig struct {
	Provider  string `json:"provider"`
	URL       string `json:"url,omitempty"`
	ClientKey string `json:"clientKey,omitempty"`
}

// JSONModelDescription 是 config.json 里的模型描述。
type JSONModelDescription struct {
	CompletionOptions            *BaseCompletionOptions `json:"completionOptions,omitempty"`
	Capabilities                 *ModelCapability       `json:"capabilities,omitempty"`
	RequestOptions               *RequestOptions        `json:"requestOptions,omitempty"`
	CacheBehavior                *CacheBehavior         `json:"cacheBehavior,omitempty"`
	Title                        string                 `json:"title"`
	Provider                     string                 `json:"provider"`
	UnderlyingProviderName       string                 `json:"underlyingProviderName"`
	Model                        string                 `json:"model"`
	APIKey                       string                 `json:"apiKey,omitempty"`
	APIBase                      string                 `json:"apiBase,omitempty"`
	Template                     TemplateType           `json:"template,omitempty"`
	SystemMessage                string                 `json:"systemMessage,omitempty"`
	Region                       string                 `json:"region,omitempty"`
	Profile                      string                 `json:"profile,omitempty"`
	ModelARN                     string                 `json:"modelArn,omitempty"`
	APIType                      string                 `json:"apiType,omitempty"`
	APIVersion                   string                 `json:"apiVersion,omitempty"`
	Deployment                   string                 `json:"deployment,omitempty"`
	ProjectID                    string                 `json:"projectId,omitempty"`
	AccountID                    string                 `json:"accountId,omitempty"`
	AIGatewaySlug                string                 `json:"aiGatewaySlug,omitempty"`
	DeploymentID                 string                 `json:"deploymentId,omitempty"`
	ContextLength                int                    `json:"contextLength,omitempty"`
	MaxStopWords                 int                    `json:"maxStopWords,omitempty"`
	UseLegacyCompletionsEndpoint bool                   `json:"useLegacyCompletionsEndpoint,omitempty"`
	UseResponsesAPI              bool                   `json:"useResponsesApi,omitempty"`
	StreamOptions                bool                   `json:"streamOptions,omitempty"`
	IsFromAutoDetect             bool                   `json:"isFromAutoDetect,omitempty"`
}

// SerializedTntConfig 是 config.json 的序列化形态。
type SerializedTntConfig struct {
	Env                     []string                       `json:"env,omitempty"`
	AllowAnonymousTelemetry *bool                          `json:"allowAnonymousTelemetry,omitempty"`
	Models                  []JSONModelDescription         `json:"models"`
	SystemMessage           string                         `json:"systemMessage,omitempty"`
	CompletionOptions       *BaseCompletionOptions         `json:"completionOptions,omitempty"`
	RequestOptions          *RequestOptions                `json:"requestOptions,omitempty"`
	SlashCommands           []SlashCommandDescription      `json:"slashCommands,omitempty"`
	CustomCommands          []CustomCommand                `json:"customCommands,omitempty"`
	ContextProviders        []ContextProviderWithParams    `json:"contextProviders,omitempty"`
	DisableIndexing         *bool                          `json:"disableIndexing,omitempty"`
	DisableSessionTitles    *bool                          `json:"disableSessionTitles,omitempty"`
	UserToken               string                         `json:"userToken,omitempty"`
	EmbeddingsProvider      *EmbeddingsProviderDescription `json:"embeddingsProvider,omitempty"`
	TabAutocompleteModel    any                            `json:"tabAutocompleteModel,omitempty"`
	TabAutocompleteOptions  *TabAutocompleteOptions        `json:"tabAutocompleteOptions,omitempty"`
	UI                      *TntUIConfig                   `json:"ui,omitempty"`
	Reranker                *RerankerDescription           `json:"reranker,omitempty"`
	Experimental            *ExperimentalConfig            `json:"experimental,omitempty"`
	Analytics               *AnalyticsConfig               `json:"analytics,omitempty"`
	Docs                    []SiteIndexingConfig           `json:"docs,omitempty"`
	Data                    []DataDestination              `json:"data,omitempty"`
}

type ConfigMergeType = string

// TntRcJson 是 .tntrc.json 的形态。
type TntRcJson struct {
	SerializedTntConfig
	MergeBehavior ConfigMergeType `json:"mergeBehavior"`
}

// Config 是用户的简化配置接口。
type Config struct {
	AllowAnonymousTelemetry *bool                   `json:"allowAnonymousTelemetry,omitempty"`
	Models                  []any                   `json:"models"`
	SystemMessage           string                  `json:"systemMessage,omitempty"`
	CompletionOptions       *BaseCompletionOptions  `json:"completionOptions,omitempty"`
	RequestOptions          *RequestOptions         `json:"requestOptions,omitempty"`
	SlashCommands           []any                   `json:"slashCommands,omitempty"`
	ContextProviders        []any                   `json:"contextProviders,omitempty"`
	DisableIndexing         *bool                   `json:"disableIndexing,omitempty"`
	DisableSessionTitles    *bool                   `json:"disableSessionTitles,omitempty"`
	UserToken               string                  `json:"userToken,omitempty"`
	EmbeddingsProvider      ILLM                    `json:"-"`
	TabAutocompleteModel    any                     `json:"tabAutocompleteModel,omitempty"`
	TabAutocompleteOptions  *TabAutocompleteOptions `json:"tabAutocompleteOptions,omitempty"`
	UI                      *TntUIConfig            `json:"ui,omitempty"`
	Reranker                ILLM                    `json:"-"`
	Experimental            *ExperimentalConfig     `json:"experimental,omitempty"`
	Analytics               *AnalyticsConfig        `json:"analytics,omitempty"`
	Docs                    []SiteIndexingConfig    `json:"docs,omitempty"`
	Data                    []DataDestination       `json:"data,omitempty"`
}

// TntConfig 是运行时解析后的完整配置。
type TntConfig struct {
	AllowAnonymousTelemetry *bool                    `json:"allowAnonymousTelemetry,omitempty"`
	CompletionOptions       *BaseCompletionOptions   `json:"completionOptions,omitempty"`
	RequestOptions          *RequestOptions          `json:"requestOptions,omitempty"`
	SlashCommands           []SlashCommandWithSource `json:"slashCommands"`
	ContextProviders        []IContextProvider       `json:"-"`
	DisableSessionTitles    *bool                    `json:"disableSessionTitles,omitempty"`
	DisableIndexing         *bool                    `json:"disableIndexing,omitempty"`
	UserToken               string                   `json:"userToken,omitempty"`
	TabAutocompleteOptions  *TabAutocompleteOptions  `json:"tabAutocompleteOptions,omitempty"`
	UI                      *TntUIConfig             `json:"ui,omitempty"`
	Experimental            *ExperimentalConfig      `json:"experimental,omitempty"`
	Analytics               *AnalyticsConfig         `json:"analytics,omitempty"`
	Docs                    []SiteIndexingConfig     `json:"docs,omitempty"`
	Tools                   []Tool                   `json:"tools"`
	MCPServerStatuses       []MCPServerStatus        `json:"mcpServerStatuses"`
	Rules                   []RuleWithSource         `json:"rules"`
	ModelsByRole            map[ModelRole][]ILLM     `json:"-"`
	SelectedModelByRole     map[ModelRole]ILLM       `json:"-"`
	Data                    []DataDestination        `json:"data,omitempty"`
}

// BrowserSerializedTntConfig 是发给前端的配置快照。
type BrowserSerializedTntConfig struct {
	AllowAnonymousTelemetry *bool                            `json:"allowAnonymousTelemetry,omitempty"`
	CompletionOptions       *BaseCompletionOptions           `json:"completionOptions,omitempty"`
	RequestOptions          *RequestOptions                  `json:"requestOptions,omitempty"`
	SlashCommands           []SlashCommandDescWithSource     `json:"slashCommands"`
	ContextProviders        []ContextProviderDescription     `json:"contextProviders"`
	DisableIndexing         *bool                            `json:"disableIndexing,omitempty"`
	DisableSessionTitles    *bool                            `json:"disableSessionTitles,omitempty"`
	UserToken               string                           `json:"userToken,omitempty"`
	UI                      *TntUIConfig                     `json:"ui,omitempty"`
	Experimental            *ExperimentalConfig              `json:"experimental,omitempty"`
	Analytics               *AnalyticsConfig                 `json:"analytics,omitempty"`
	Docs                    []SiteIndexingConfig             `json:"docs,omitempty"`
	Tools                   []Tool                           `json:"tools"`
	MCPServerStatuses       []MCPServerStatus                `json:"mcpServerStatuses"`
	Rules                   []RuleWithSource                 `json:"rules"`
	TabAutocompleteOptions  *TabAutocompleteOptions          `json:"tabAutocompleteOptions,omitempty"`
	ModelsByRole            map[ModelRole][]ModelDescription `json:"modelsByRole"`
	SelectedModelByRole     map[ModelRole]*ModelDescription  `json:"selectedModelByRole"`
	ModelCatalog            []ModelDescription               `json:"modelCatalog,omitempty"`
	ModelSources            *ModelSources                    `json:"modelSources,omitempty"`
}

// ModelSources 是模型表来源文件。
type ModelSources struct {
	ConfigFile   string `json:"configFile"`
	SettingsFile string `json:"settingsFile"`
}

// FilePathAndName / PackageFilePathAndName 是包路径信息。
type FilePathAndName struct {
	Path string `json:"path"`
	Name string `json:"name"`
}

type PackageFilePathAndName struct {
	FilePathAndName
	PackageRegistry string `json:"packageRegistry"`
}

// ParsedPackageInfo 是解析出的包信息。
type ParsedPackageInfo struct {
	Name        string                 `json:"name"`
	PackageFile PackageFilePathAndName `json:"packageFile"`
	Language    string                 `json:"language"`
	Version     string                 `json:"version"`
}

// PackageDetails 是包文档链接信息。
type PackageDetails struct {
	DocsLink        string `json:"docsLink,omitempty"`
	DocsLinkWarning string `json:"docsLinkWarning,omitempty"`
	Title           string `json:"title,omitempty"`
	Description     string `json:"description,omitempty"`
	Repo            string `json:"repo,omitempty"`
	License         string `json:"license,omitempty"`
}

type PackageDetailsSuccess struct {
	PackageDetails
	DocsLink string `json:"docsLink"`
}

// PackageDocsResult 是包文档查询结果。
type PackageDocsResult struct {
	PackageInfo ParsedPackageInfo
	Error       string
	Details     *PackageDetailsSuccess
}

// TerminalOptions 是终端命令选项。
type TerminalOptions struct {
	TerminalName      string `json:"terminalName,omitempty"`
	ReuseTerminal     bool   `json:"reuseTerminal,omitempty"`
	WaitForCompletion bool   `json:"waitForCompletion,omitempty"`
}

type RuleSource = string

// RuleMetadata 是规则元数据。
type RuleMetadata struct {
	Name        string     `json:"name,omitempty"`
	Slug        string     `json:"slug,omitempty"`
	Source      RuleSource `json:"source"`
	Globs       any        `json:"globs,omitempty"`
	Regex       any        `json:"regex,omitempty"`
	Description string     `json:"description,omitempty"`
	SourceFile  string     `json:"sourceFile,omitempty"`
	AlwaysApply *bool      `json:"alwaysApply,omitempty"`
	Invokable   *bool      `json:"invokable,omitempty"`
}

// RuleWithSource 是带内容的规则。
type RuleWithSource struct {
	RuleMetadata
	Rule string `json:"rule"`
}

// Skill 是加载后的技能。
type Skill struct {
	Name             string   `json:"name"`
	Description      string   `json:"description"`
	Path             string   `json:"path"`
	Content          string   `json:"content"`
	Files            []string `json:"files"`
	License          string   `json:"license,omitempty"`
	Group            string   `json:"group,omitempty"`
	GroupDescription string   `json:"groupDescription,omitempty"`
	URI              string   `json:"uri,omitempty"`
}

// CompleteOnboardingPayload 是完成引导的载荷。
type CompleteOnboardingPayload struct {
	Mode     OnboardingModes `json:"mode"`
	Provider string          `json:"provider,omitempty"`
	APIKey   string          `json:"apiKey,omitempty"`
}

// CompiledChatMessagesReport 是消息编译报告。
type CompiledChatMessagesReport struct {
	CompiledChatMessages []ChatMessage          `json:"compiledChatMessages"`
	DidPrune             bool                   `json:"didPrune"`
	ContextPercentage    float64                `json:"contextPercentage"`
	TokenBreakdown       *ContextTokenBreakdown `json:"tokenBreakdown,omitempty"`
}

// ContextTokenBreakdown 是上下文 token 明细。
type ContextTokenBreakdown struct {
	SystemPrompt  int `json:"systemPrompt"`
	Tools         int `json:"tools"`
	MCP           int `json:"mcp"`
	Skills        int `json:"skills"`
	Conversation  int `json:"conversation"`
	Used          int `json:"used"`
	Available     int `json:"available"`
	ContextLength int `json:"contextLength"`
}

// AddToChatPayload 是添加到聊天的文件列表。
type AddToChatPayload struct {
	Data []AddToChatPayloadItem `json:"data"`
}

type AddToChatPayloadItem struct {
	Type     string `json:"type"`
	FullPath string `json:"fullPath"`
	Name     string `json:"name"`
}

// MessageOption 是消息编译选项。
type MessageOption struct {
	Precompiled bool `json:"precompiled"`
}

// SymbolKind 是 LSP 符号类型（已按 vscode.SymbolKind 偏移一位）。
type SymbolKind int

const (
	SymbolKindFile          SymbolKind = 0
	SymbolKindModule        SymbolKind = 1
	SymbolKindNamespace     SymbolKind = 2
	SymbolKindPackage       SymbolKind = 3
	SymbolKindClass         SymbolKind = 4
	SymbolKindMethod        SymbolKind = 5
	SymbolKindProperty      SymbolKind = 6
	SymbolKindField         SymbolKind = 7
	SymbolKindConstructor   SymbolKind = 8
	SymbolKindEnum          SymbolKind = 9
	SymbolKindInterface     SymbolKind = 10
	SymbolKindFunction      SymbolKind = 11
	SymbolKindVariable      SymbolKind = 12
	SymbolKindConstant      SymbolKind = 13
	SymbolKindString        SymbolKind = 14
	SymbolKindNumber        SymbolKind = 15
	SymbolKindBoolean       SymbolKind = 16
	SymbolKindArray         SymbolKind = 17
	SymbolKindObject        SymbolKind = 18
	SymbolKindKey           SymbolKind = 19
	SymbolKindNull          SymbolKind = 20
	SymbolKindEnumMember    SymbolKind = 21
	SymbolKindStruct        SymbolKind = 22
	SymbolKindEvent         SymbolKind = 23
	SymbolKindOperator      SymbolKind = 24
	SymbolKindTypeParameter SymbolKind = 25

	SymbolTagDeprecated SymbolTag = 1
)

// SymbolTag 是符号标签类型。
type SymbolTag int

// DocumentSymbol 是文档符号。
type DocumentSymbol struct {
	Name           string           `json:"name"`
	Detail         string           `json:"detail,omitempty"`
	Kind           SymbolKind       `json:"kind"`
	Tags           []SymbolTag      `json:"tags,omitempty"`
	Deprecated     bool             `json:"deprecated,omitempty"`
	Range          Range            `json:"range"`
	SelectionRange Range            `json:"selectionRange"`
	Children       []DocumentSymbol `json:"children,omitempty"`
}

var _ = url.URL{}
