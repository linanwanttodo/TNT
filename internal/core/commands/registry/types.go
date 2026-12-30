// 各界面（CLI、VS Code、ACP、serve）共享的斜杠命令词汇。本模块是叶子：
// 纯数据类型，无 Node 依赖、无运行时依赖，宿主可把描述符作为普通 JSON
// 跨 webview 消息边界传递。描述符只描述命令，不执行命令。
//
// 来源：core/commands/registry/types.ts
package registry

// CommandSurface 是命令可出现的宿主界面。
type CommandSurface = string

// CommandKind 区分系统命令（宿主/引擎执行，绝不作为提示词发给模型）
// 与 prompt 命令（展开为提示文本并按普通回合运行）。
type CommandKind = string

// CommandSource 表示命令贡献来源。
type CommandSource = string

// CommandKind / CommandSource 取值。
const (
	CommandKindSystem = "system"
	CommandKindPrompt = "prompt"

	CommandSourceBuiltin   = "builtin"
	CommandSourceRemote    = "remote"
	CommandSourceCustom    = "custom"
	CommandSourcePrompt    = "prompt"
	CommandSourceRule      = "rule"
	CommandSourceLocal     = "local"
	CommandSourceSkill     = "skill"
	CommandSourcePlugin    = "plugin"
	CommandSourceMCPPrompt = "mcp-prompt"
)

// CommandSubcommand 是可补全的首个参数，例如 `/think high`。
type CommandSubcommand struct {
	Name string `json:"name"`
	// DescriptionKey 是宿主翻译的 i18n key，优先于 Description。
	DescriptionKey string `json:"descriptionKey,omitempty"`
	// Description 是字面描述，供自带文本的来源使用。
	Description string `json:"description,omitempty"`
}

// CommandDescriptor 描述一个命令。
type CommandDescriptor struct {
	// Name 是不带前导 `/` 的命令名，例如 "compact"。
	Name string `json:"name"`
	// Aliases 是解析到同一命令的别名，例如 ["sessions"]。
	Aliases []string `json:"aliases,omitempty"`
	// DescriptionKey 是宿主翻译的 i18n key，优先于 Description。
	DescriptionKey string `json:"descriptionKey,omitempty"`
	// Description 是字面描述，供自带文本的来源使用。
	Description string        `json:"description,omitempty"`
	Kind        CommandKind   `json:"kind"`
	Source      CommandSource `json:"source"`
	// Surfaces 是提供该命令的界面；省略表示所有界面。
	Surfaces []CommandSurface `json:"surfaces,omitempty"`
	// ArgsHint 是补全/帮助用的参数提示，例如 "<session-id>"。
	ArgsHint    string              `json:"argsHint,omitempty"`
	Subcommands []CommandSubcommand `json:"subcommands,omitempty"`
	// Immediate 表示在面板选中命令时无参数直接执行。
	Immediate bool `json:"immediate,omitempty"`
	// Hidden 表示可执行但不出现在补全列表里。
	Hidden bool `json:"hidden,omitempty"`
}

// CommandResult 是执行命令的唯一结果。TS 用可辨识联合取代旧的标志袋，
// 命令只返回一种意图，由各宿主决定如何呈现。
type CommandResult struct {
	// Type 为 message / prompt / hostAction / sessionOp / stateChange / error / none。
	Type string `json:"type"`
	// Text 是本地文本输出（message）或展开后的提示文本（prompt）。
	Text string `json:"text,omitempty"`
	// LocalOnly 表示只展示给用户、不进入历史（message 分支恒为 true）。
	LocalOnly bool `json:"localOnly,omitempty"`
	// Action 是宿主应执行的 UI 动作（hostAction）。
	Action map[string]any `json:"action,omitempty"`
	// Op 是会话操作（sessionOp）：clear / compact / load。
	Op        string `json:"op,omitempty"`
	SessionID string `json:"sessionId,omitempty"`
	// Change 是引擎状态变化（stateChange）。
	Change map[string]any `json:"change,omitempty"`
	// Message 是错误文案（error）。
	Message string `json:"message,omitempty"`
}
