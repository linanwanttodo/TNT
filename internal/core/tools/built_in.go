// 文件用途：内置工具名称枚举、分组名与客户端工具实现列表；
// 同时内联工具运行时契约（core/tools/types.ts 的最小子集），因为同包
// 其它文件（11.2/11.3/11.4）尚未落盘时本包必须先可编译。
//
// 来源：core/tools/builtIn.ts
package tools

import "context"

// BuiltInToolNames 是 core/tools/builtIn.ts 里的内置工具名枚举。
const (
	BuiltInToolNamesReadFile             = "read_file"
	BuiltInToolNamesReadFileRange        = "read_file_range"
	BuiltInToolNamesEditExistingFile     = "edit_existing_file"
	BuiltInToolNamesSingleFindAndReplace = "single_find_and_replace"
	BuiltInToolNamesMultiEdit            = "multi_edit"
	BuiltInToolNamesReadCurrentlyOpen    = "read_currently_open_file"
	BuiltInToolNamesCreateNewFile        = "create_new_file"
	BuiltInToolNamesRunTerminalCommand   = "run_terminal_command"
	BuiltInToolNamesGrepSearch           = "grep_search"
	BuiltInToolNamesFileGlobSearch       = "file_glob_search"
	BuiltInToolNamesViewDiff             = "view_diff"
	BuiltInToolNamesLSTool               = "ls"
	BuiltInToolNamesCreateRuleBlock      = "create_rule_block"
	BuiltInToolNamesRequestRule          = "request_rule"
	BuiltInToolNamesFetchURLContent      = "fetch_url_content"
	BuiltInToolNamesCodebaseTool         = "codebase"
	BuiltInToolNamesReadSkill            = "read_skill"

	// 暂时不进入 allTools 的两项。
	BuiltInToolNamesViewRepoMap      = "view_repo_map"
	BuiltInToolNamesViewSubdirectory = "view_subdirectory"
)

// BuiltInGroupName 是内置工具分组名称。
const BuiltInGroupName = "Built-In"

// ClientToolsImpls 是由客户端实现的内置工具列表。
var ClientToolsImpls = []string{
	BuiltInToolNamesEditExistingFile,
	BuiltInToolNamesSingleFindAndReplace,
	BuiltInToolNamesMultiEdit,
}

// -----------------------------------------------------------------------------
// 以下为 core/tools/types.ts 中工具运行时契约的最小内联移植。
// 11.4 子批次落盘 types.go 后应改为复用其定义，避免重复声明。
// -----------------------------------------------------------------------------

// ParameterSchema 是 JSON Schema 兼容的参数定义。
type ParameterSchema struct {
	Type        string                     `json:"type"`
	Description string                     `json:"description,omitempty"`
	Enum        []string                   `json:"enum,omitempty"`
	Required    []string                   `json:"required,omitempty"`
	Properties  map[string]ParameterSchema `json:"properties,omitempty"`
	MaxItems    *int                       `json:"maxItems,omitempty"`
	Items       *ParameterSchemaItems      `json:"items,omitempty"`
}

// ParameterSchemaItems 是数组元素的 schema。
type ParameterSchemaItems struct {
	Type       string                     `json:"type"`
	Properties map[string]ParameterSchema `json:"properties,omitempty"`
	Required   []string                   `json:"required,omitempty"`
}

// ToolParametersSchema 是工具参数对象 schema。
type ToolParametersSchema struct {
	Type       string                     `json:"type"`
	Required   []string                   `json:"required,omitempty"`
	AnyOf      []ToolParametersAnyOfEntry `json:"anyOf,omitempty"`
	Properties map[string]ParameterSchema `json:"properties,omitempty"`
}

// ToolParametersAnyOfEntry 是 anyOf 的一个必需字段集合。
type ToolParametersAnyOfEntry struct {
	Required []string `json:"required"`
}

// ToolCallPreview 是调用前展示给用户的预览条目。
type ToolCallPreview struct {
	Type        string `json:"type"`
	Content     string `json:"content"`
	Color       string `json:"color,omitempty"`
	PaddingLeft *int   `json:"paddingLeft,omitempty"`
}

// PreprocessToolCallResult 是工具调用预处理结果。
type PreprocessToolCallResult struct {
	Preview []ToolCallPreview `json:"preview,omitempty"`
	Args    map[string]any    `json:"args"`
	Context *ToolCallIDRef    `json:"context,omitempty"`
}

// ToolCallIDRef 是预处理结果里携带的 toolCallId。
type ToolCallIDRef struct {
	ToolCallID string `json:"toolCallId"`
}

// ToolRunStatus 说明运行非正常结束的方式。
type ToolRunStatus = string

const (
	ToolRunStatusTimeout    ToolRunStatus = "timeout"
	ToolRunStatusAborted    ToolRunStatus = "aborted"
	ToolRunStatusTerminated ToolRunStatus = "terminated"
	ToolRunStatusBackground ToolRunStatus = "background"
)

// ToolRunOutcome 是工具非正常结束时报告的结果。
type ToolRunOutcome struct {
	Status string `json:"status"`
	Reason string `json:"reason"`
}

// ToolRunContext 是工具运行上下文。
type ToolRunContext struct {
	ToolCallID            string
	ParallelToolCallCount int
	ContextWindow         *int
	// Signal 对应 TS 的 AbortSignal；Go 用 context 表达取消。
	Signal context.Context
	// ReportOutcome 报告非正常结束原因。
	ReportOutcome func(ToolRunOutcome)
}

// ToolImage 是工具结果里附带的图片（base64）。
type ToolImage struct {
	MimeType string `json:"mimeType"`
	Data     string `json:"data"`
}

// ToolResult 是带结构化内容与图片的工具结果。
type ToolResult struct {
	Content string      `json:"content"`
	Images  []ToolImage `json:"images,omitempty"`
}

// ToolRunResult 是字符串或结构化 ToolResult；Go 中用 any 承载。
type ToolRunResult = any

// ToolInterruptibility 描述工具对取消信号的反应方式。
type ToolInterruptibility = string

const (
	ToolInterruptibilitySignal ToolInterruptibility = "signal"
	ToolInterruptibilitySelf   ToolInterruptibility = "self"
	ToolInterruptibilityNever  ToolInterruptibility = "never"
)

// Tool 是工具运行时的定义（对应 types.ts 中的 Tool）。
type Tool struct {
	Parameters ToolParametersSchema
	Preprocess func(args map[string]any) (PreprocessToolCallResult, error)
	Run        func(args map[string]any, context *ToolRunContext) (ToolRunResult, error)
	// ConcurrencySafe 判定一次调用能否与同批其它调用并行；nil 时按 Readonly 推断。
	ConcurrencySafe        func(args map[string]any) bool
	EvaluateToolCallPolicy func(basePolicy any, parsedArgs map[string]any) any
	Name                   string
	DisplayName            string
	Description            string
	Interruptible          ToolInterruptibility
	Readonly               bool
	IsBuiltIn              bool
}

// IsConcurrencySafe 返回本次调用是否可与同批其它调用并行：只读工具默认并行，写工具独占。
func (t Tool) IsConcurrencySafe(args map[string]any) bool {
	if t.ConcurrencySafe != nil {
		return t.ConcurrencySafe(args)
	}
	return t.Readonly
}

// ToolResultContent 从 ToolRunResult 里提取文本内容。
func ToolResultContent(result ToolRunResult) string {
	switch value := result.(type) {
	case string:
		return value
	case ToolResult:
		return value.Content
	case *ToolResult:
		if value != nil {
			return value.Content
		}
	}
	return ""
}
