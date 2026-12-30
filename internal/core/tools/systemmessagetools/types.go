// Package systemmessagetools 实现系统消息工具框架：把工具定义渲染成文本代码块，
// 并把模型输出的工具调用代码块解析回结构化增量。
// 来源：core/tools/systemMessageTools/types.ts
package systemmessagetools

import "github.com/linanwanttodo/TNT/internal/core"

// SystemMessageToolsFramework 是系统消息工具框架需要实现的行为集合。
// TS 接口中的只读属性在 Go 中以无参方法暴露。
type SystemMessageToolsFramework interface {
	AcceptedToolCallStarts() [][2]string

	ToolCallStateToSystemToolCall(state core.ToolCallState) string

	HandleToolCallBuffer(chunk string, state *ToolCallParseState) (*core.ToolCallDelta, error)

	ToolToSystemToolDefinition(tool core.Tool) string

	SystemMessagePrefix() string

	SystemMessageSuffix() string

	ExampleDynamicToolDefinition() string

	ExampleDynamicToolCall() string

	CreateSystemMessageExampleCall(toolName string, prefix string, exampleArgs []any) string
}

// ToolCallParseState 是逐行解析工具调用代码块的累积状态。
type ToolCallParseState struct {
	ProcessedArgNames map[string]struct{} // 对应 TS 的 Set<string>
	ToolCallID        string
	CurrentArgName    string // 空串表示当前不在参数体内（对应 TS 的 undefined）
	CurrentArgChunks  []string
	LineChunks        [][]string
	CurrentLineIndex  int
	IsWithinArgStart  bool
	Done              bool
}

// GetInitialToolCallParseState 创建初始解析状态并生成工具调用 ID。
func GetInitialToolCallParseState() *ToolCallParseState {
	return &ToolCallParseState{
		ToolCallID:        GenerateOpenAIToolCallID(),
		CurrentArgChunks:  []string{},
		ProcessedArgNames: map[string]struct{}{},
		LineChunks:        [][]string{},
	}
}
