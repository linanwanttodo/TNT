// 定义 Webview 与 Core 之间的协议消息集合及管理/设置/存储视图类型。
// 来源：core/protocol/coreWebview.ts
package protocol

// StorageCategoryView 是一类状态目录的占用视图。
type StorageCategoryView struct {
	ID          string   `json:"id"`
	Label       string   `json:"label"`
	Description string   `json:"description"`
	Deletable   bool     `json:"deletable"`
	Paths       []string `json:"paths"`
	SizeBytes   int64    `json:"sizeBytes"`
	FileCount   int      `json:"fileCount"`
	MaxBytes    *int64   `json:"maxBytes,omitempty"`
}

// StorageLimits 是索引/缓存的容量上限。
type StorageLimits struct {
	IndexMaxBytes int64 `json:"indexMaxBytes"`
	CacheMaxBytes int64 `json:"cacheMaxBytes"`
}

// StorageLimitSources 是上限来源说明。
type StorageLimitSources struct {
	Index string `json:"index"`
	Cache string `json:"cache"`
}

// StorageUsageView 是整体存储占用视图。
type StorageUsageView struct {
	Root         string                `json:"root"`
	GeneratedAt  string                `json:"generatedAt"`
	TotalBytes   int64                 `json:"totalBytes"`
	Categories   []StorageCategoryView `json:"categories"`
	ConfigFiles  []string              `json:"configFiles"`
	Limits       StorageLimits         `json:"limits"`
	LimitSources StorageLimitSources   `json:"limitSources"`
	Warnings     []string              `json:"warnings"`
}

// StorageDeleteView 是删除一类存储后的结果。
type StorageDeleteView struct {
	FreedBytes int64            `json:"freedBytes"`
	Deleted    []string         `json:"deleted"`
	Errors     []string         `json:"errors"`
	Usage      StorageUsageView `json:"usage"`
}

// StorageUninstallView 是卸载/清理入口的结果。
type StorageUninstallView struct {
	OK      bool   `json:"ok"`
	Message string `json:"message,omitempty"`
}

// StorageSessionView 是会话存储的一项。
type StorageSessionView struct {
	ID          string `json:"id"`
	Kind        string `json:"kind"`
	Title       string `json:"title,omitempty"`
	SizeBytes   int64  `json:"sizeBytes"`
	UpdatedAtMs int64  `json:"updatedAtMs"`
	Leased      bool   `json:"leased"`
	Symlinked   bool   `json:"symlinked"`
}

// StorageSessionsView 是会话存储列表。
type StorageSessionsView struct {
	Sessions []StorageSessionView `json:"sessions"`
}

// StorageDeleteSessionView 是删除单个会话的结果。
type StorageDeleteSessionView struct {
	OK        bool                 `json:"ok"`
	TrashedTo string               `json:"trashedTo,omitempty"`
	Error     string               `json:"error,omitempty"`
	Sessions  []StorageSessionView `json:"sessions"`
}

// PluginContributions 是插件声明贡献数量。
type PluginContributions struct {
	Skills     int `json:"skills"`
	Commands   int `json:"commands"`
	Agents     int `json:"agents"`
	MCPServers int `json:"mcpServers"`
	Hooks      int `json:"hooks"`
}

// PluginComponentNames 是插件树里实际包含的贡献名。
type PluginComponentNames struct {
	Skills     []string `json:"skills"`
	Commands   []string `json:"commands"`
	Agents     []string `json:"agents"`
	MCPServers []string `json:"mcpServers"`
	Hooks      []string `json:"hooks"`
}

// TokenEstimate 是上下文成本估算。
type TokenEstimate struct {
	Tokens int `json:"tokens"`
	Chars  int `json:"chars"`
}

// InstalledPluginView 是已安装插件视图。
type InstalledPluginView struct {
	ID             string                `json:"id"`
	Name           string                `json:"name"`
	Marketplace    string                `json:"marketplace,omitempty"`
	Version        string                `json:"version,omitempty"`
	Description    string                `json:"description,omitempty"`
	Author         string                `json:"author,omitempty"`
	Enabled        bool                  `json:"enabled"`
	Contributions  *PluginContributions  `json:"contributions,omitempty"`
	ComponentNames *PluginComponentNames `json:"componentNames,omitempty"`
	TokenEstimate  *TokenEstimate        `json:"tokenEstimate,omitempty"`
}

// PluginCatalogEntryView 是市场目录条目视图。
type PluginCatalogEntryView struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	Marketplace    string   `json:"marketplace"`
	Version        string   `json:"version,omitempty"`
	Description    string   `json:"description,omitempty"`
	Author         string   `json:"author,omitempty"`
	Category       string   `json:"category,omitempty"`
	Tags           []string `json:"tags,omitempty"`
	Source         string   `json:"source"`
	ComponentTypes []string `json:"componentTypes,omitempty"`
	Dependencies   []string `json:"dependencies,omitempty"`
	Installed      bool     `json:"installed"`
	Enabled        *bool    `json:"enabled,omitempty"`
	Installs       *int     `json:"installs,omitempty"`
}

// MarketplaceView 是已注册市场来源视图。
type MarketplaceView struct {
	Name        string `json:"name"`
	Source      string `json:"source"`
	Available   *int   `json:"available,omitempty"`
	Installed   int    `json:"installed"`
	LastUpdated string `json:"lastUpdated,omitempty"`
	Error       string `json:"error,omitempty"`
	ReadOnly    *bool  `json:"readOnly,omitempty"`
}

// PluginErrorView 是插件系统错误视图。
type PluginErrorView struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Detail      string `json:"detail"`
	Marketplace string `json:"marketplace,omitempty"`
}

// PluginDetailView 是插件详情页视图。
type PluginDetailView struct {
	ID                string                `json:"id"`
	Name              string                `json:"name"`
	Marketplace       string                `json:"marketplace,omitempty"`
	Version           string                `json:"version,omitempty"`
	Description       string                `json:"description,omitempty"`
	Author            string                `json:"author,omitempty"`
	Category          string                `json:"category,omitempty"`
	Tags              []string              `json:"tags,omitempty"`
	Source            string                `json:"source,omitempty"`
	ComponentTypes    []string              `json:"componentTypes,omitempty"`
	Dependencies      []string              `json:"dependencies"`
	DependencySources []string              `json:"dependencySources"`
	Installed         bool                  `json:"installed"`
	Enabled           *bool                 `json:"enabled,omitempty"`
	ComponentNames    *PluginComponentNames `json:"componentNames,omitempty"`
	TokenEstimate     *TokenEstimate        `json:"tokenEstimate,omitempty"`
	Installs          *int                  `json:"installs,omitempty"`
}

// PluginInstallPreview 是安装前的信任门预览。
type PluginInstallPreview struct {
	ID                string   `json:"id"`
	Name              string   `json:"name"`
	Marketplace       string   `json:"marketplace"`
	Version           string   `json:"version,omitempty"`
	Description       string   `json:"description,omitempty"`
	Author            string   `json:"author,omitempty"`
	Source            string   `json:"source"`
	ComponentTypes    []string `json:"componentTypes,omitempty"`
	Dependencies      []string `json:"dependencies"`
	DependencySources []string `json:"dependencySources,omitempty"`
	AlreadyInstalled  bool     `json:"alreadyInstalled"`
}

// PluginManageRequest 是 plugins/manage 的请求（按 Action 判别）。
type PluginManageRequest struct {
	Action    string `json:"action"`
	Query     string `json:"query,omitempty"`
	ID        string `json:"id,omitempty"`
	Confirmed *bool  `json:"confirmed,omitempty"`
	Enabled   *bool  `json:"enabled,omitempty"`
	Source    string `json:"source,omitempty"`
	Name      string `json:"name,omitempty"`
}

// PluginManageResult 是 plugins/manage 的结果。
type PluginManageResult struct {
	Status       string                   `json:"status"`
	Message      string                   `json:"message,omitempty"`
	Error        string                   `json:"error,omitempty"`
	Plugins      []InstalledPluginView    `json:"plugins,omitempty"`
	Results      []PluginCatalogEntryView `json:"results,omitempty"`
	Preview      *PluginInstallPreview    `json:"preview,omitempty"`
	Detail       *PluginDetailView        `json:"detail,omitempty"`
	Marketplaces []MarketplaceView        `json:"marketplaces,omitempty"`
	Errors       []PluginErrorView        `json:"errors,omitempty"`
	Warning      string                   `json:"warning,omitempty"`
}

// McpServerView 是共享 mcp.json 里的服务器视图。
type McpServerView struct {
	Name            string   `json:"name"`
	Target          string   `json:"target,omitempty"`
	Enabled         bool     `json:"enabled"`
	EnvKeys         []string `json:"envKeys,omitempty"`
	SecurityWarning string   `json:"securityWarning,omitempty"`
}

// McpCatalogEntryView 是 MCP 目录条目视图。
type McpCatalogEntryView struct {
	Name        string   `json:"name"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Origin      string   `json:"origin"` // curated | registry
	Target      string   `json:"target,omitempty"`
	EnvKeys     []string `json:"envKeys,omitempty"`
	Installed   bool     `json:"installed"`
}

// McpInstallPreview 是 MCP 安装前预览。
type McpInstallPreview struct {
	Name             string   `json:"name"`
	Title            string   `json:"title"`
	Description      string   `json:"description"`
	Origin           string   `json:"origin"`
	Target           string   `json:"target,omitempty"`
	EnvKeys          []string `json:"envKeys,omitempty"`
	AlreadyInstalled bool     `json:"alreadyInstalled"`
	PreservedEnvKeys []string `json:"preservedEnvKeys,omitempty"`
}

// McpManageRequest 是 mcp/manage 的请求（按 Action 判别）。
type McpManageRequest struct {
	Action    string `json:"action"`
	Query     string `json:"query,omitempty"`
	Name      string `json:"name,omitempty"`
	Confirmed *bool  `json:"confirmed,omitempty"`
	Enabled   *bool  `json:"enabled,omitempty"`
}

// McpManageResult 是 mcp/manage 的结果。
type McpManageResult struct {
	Status  string                `json:"status"`
	Message string                `json:"message,omitempty"`
	Error   string                `json:"error,omitempty"`
	Servers []McpServerView       `json:"servers,omitempty"`
	Results []McpCatalogEntryView `json:"results,omitempty"`
	Preview *McpInstallPreview    `json:"preview,omitempty"`
	Warning string                `json:"warning,omitempty"`
}

// AgentQuestionResponse 是 GUI 对 question.requested 的回答。
type AgentQuestionResponse struct {
	SessionID      string                `json:"sessionId"`
	RequestID      string                `json:"requestId"`
	Answer         string                `json:"answer,omitempty"`
	IsCustomAnswer *bool                 `json:"isCustomAnswer,omitempty"`
	Answers        []AgentQuizItemAnswer `json:"answers,omitempty"`
	Cancelled      *bool                 `json:"cancelled,omitempty"`
}

// AgentTurnRequest 是 agent/runTurn 的请求。
type AgentTurnRequest struct {
	SessionID    string            `json:"sessionId"`
	History      any               `json:"history"` // []core.ChatHistoryItem
	Mode         string            `json:"mode"`
	AgentMode    string            `json:"agentMode"`
	ModelTitle   string            `json:"modelTitle,omitempty"`
	ToolPolicies map[string]string `json:"toolPolicies,omitempty"`
	ToolGroups   map[string]string `json:"toolGroups,omitempty"`
	CodeMode     *bool             `json:"codeMode,omitempty"`
}

// SettingsSourceView 是设置项的来源视图。
type SettingsSourceView struct {
	Scope    string `json:"scope"`
	Kind     string `json:"kind"`
	Path     string `json:"path"`
	Readonly bool   `json:"readonly"`
}

// SettingsLayerView 是设置层视图。
type SettingsLayerView struct {
	SettingsSourceView
	Exists bool `json:"exists"`
}

// SettingsAddModelInput 是新增模型输入。
type SettingsAddModelInput struct {
	Name          string   `json:"name"`
	Provider      string   `json:"provider"`
	Model         string   `json:"model"`
	APIBase       string   `json:"apiBase,omitempty"`
	ContextLength *int     `json:"contextLength,omitempty"`
	Roles         []string `json:"roles,omitempty"`
}

// SettingsPayload 是设置镜像。
type SettingsPayload struct {
	Settings map[string]any                `json:"settings"`
	Sources  map[string]SettingsSourceView `json:"sources,omitempty"`
	Layers   []SettingsLayerView           `json:"layers,omitempty"`
	Errors   []string                      `json:"errors,omitempty"`
}

// AgentPanelMachine 是编辑区 Agent 面板可选机器。
type AgentPanelMachine struct {
	ID         string `json:"id"`
	Kind       string `json:"kind"` // local | remote
	RemoteName string `json:"remoteName,omitempty"`
	Current    bool   `json:"current"`
}

// AgentPanelContext 是编辑区 Agent 面板的本地状态。
type AgentPanelContext struct {
	Branch   string              `json:"branch,omitempty"`
	IsGit    bool                `json:"isGit"`
	Machine  string              `json:"machine"`
	Machines []AgentPanelMachine `json:"machines"`
}

// AgentPanelBranches 是分支列表视图。
type AgentPanelBranches struct {
	Current  string   `json:"current,omitempty"`
	Branches []string `json:"branches"`
}

// ToCoreFromWebviewProtocol 是 webview 发往 core 的消息名。
var ToCoreFromWebviewProtocol = mergeProtocol(ToCoreFromIdeOrWebviewProtocol, Protocol{
	"didChangeSelectedProfile":    {},
	"agentPanel/context":          {},
	"agentPanel/branches":         {},
	"agentPanel/checkoutBranch":   {},
	"agentPanel/createBranch":     {},
	"agentPanel/selectMachine":    {},
	"permissions/setMode":         {},
	"plugins/list":                {},
	"plugins/manage":              {},
	"mcp/manage":                  {},
	"settings/get":                {},
	"settings/update":             {},
	"settings/setSecret":          {},
	"settings/saveModelSecret":    {},
	"settings/addModel":           {},
	"settings/deleteModel":        {},
	"settings/openEditor":         {},
	"scheduled/openEditor":        {},
	"settings/reportLocalStorage": {},
	"commands/list":               {},
	"storage/usage":               {},
	"storage/delete":              {},
	"storage/uninstall":           {},
	"storage/sessions":            {},
	"storage/deleteSession":       {},
	"commands/execute":            {},
	"agent/runTurn":               {},
	"agent/interruptTurn":         {},
	"agent/permissionResponse":    {},
	"agent/questionResponse":      {},
	"acp/listKernels":             {},
	"acp/openSession":             {},
	"acp/setConfigOption":         {},
	"acp/setMode":                 {},
	"acp/closeSession":            {},
	"acp/manageKernel":            {},
	"meeting/getState":            {},
	"meeting/create":              {},
	"meeting/say":                 {},
	"meeting/review":              {},
	"meeting/summarize":           {},
	"meeting/stop":                {},
	"meeting/permission":          {},
	"meeting/mergePlan":           {},
	"meeting/mergeApply":          {},
	"meeting/processLog":          {},
	"composer/transcribe":         {},
	"composer/polishVoice":        {},
	"composer/optimizePrompt":     {},
	"composer/suggestNext":        {},
})

// ToWebviewFromCoreProtocol 是 core 发往 webview 的消息名。
var ToWebviewFromCoreProtocol = mergeProtocol(ToWebviewFromIdeOrCoreProtocol, Protocol{
	"agent/event":            {},
	"session/changed":        {},
	"acp/kernelStateChanged": {},
	"meeting/event":          {},
	"settings/changed":       {},
})
