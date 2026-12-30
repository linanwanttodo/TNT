// 把系统消息工具渲染成工具使用说明段，并追加到系统消息。
// 来源：core/tools/systemMessageTools/buildToolsSystemMessage.ts
package systemmessagetools

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
)

// ToolInstructionsTag 是工具使用说明段的开标签。
const ToolInstructionsTag = "<tool_use_instructions>"

// GenerateToolsSystemMessage 生成 `<tool_use_instructions>` 说明段。
func GenerateToolsSystemMessage(tools []core.Tool, framework SystemMessageToolsFramework) string {
	if len(tools) == 0 {
		return ""
	}
	withPredefinedMessage := make([]core.Tool, 0)
	withDynamicMessage := make([]core.Tool, 0)
	for _, tool := range tools {
		if tool.SystemMessageDescription != nil {
			withPredefinedMessage = append(withPredefinedMessage, tool)
		} else {
			withDynamicMessage = append(withDynamicMessage, tool)
		}
	}

	instructions := make([]string, 0)
	instructions = append(instructions, ToolInstructionsTag)
	instructions = append(instructions, framework.SystemMessagePrefix())

	if len(withPredefinedMessage) > 0 {
		instructions = append(instructions, "\nThe following tools are available to you:")
		for _, tool := range withPredefinedMessage {
			description := tool.SystemMessageDescription
			definition := framework.CreateSystemMessageExampleCall(
				tool.Function.Name,
				description.Prefix,
				description.ExampleArgs,
			)
			instructions = append(instructions, "\n"+definition)
		}
	}

	if len(withDynamicMessage) > 0 {
		instructions = append(instructions,
			"\nAlso, these additional tool definitions show other tools you can call with the same syntax:")

		for _, tool := range withDynamicMessage {
			definition, ok := safeToolToSystemToolDefinition(framework, tool)
			if !ok {
				serialized, _ := json.Marshal(tool)
				fmt.Fprintln(os.Stderr, "Failed to convert tool to system message tool:\n"+string(serialized))
				continue
			}
			instructions = append(instructions, "\n"+definition)
		}

		instructions = append(instructions, "\nFor example, this tool definition:\n")
		instructions = append(instructions, framework.ExampleDynamicToolDefinition())
		instructions = append(instructions, "\nCan be called like this:\n")
		instructions = append(instructions, framework.ExampleDynamicToolCall())
	}

	instructions = append(instructions, "\n"+framework.SystemMessageSuffix())
	instructions = append(instructions, CloseTag(ToolInstructionsTag))
	return strings.Join(instructions, "\n")
}

// safeToolToSystemToolDefinition 等价于 TS 的 try/catch：
// 转换抛错时返回 false，调用方打印诊断并跳过该工具。
func safeToolToSystemToolDefinition(framework SystemMessageToolsFramework, tool core.Tool) (definition string, ok bool) {
	defer func() {
		if recovered := recover(); recovered != nil {
			definition = ""
			ok = false
		}
	}()
	return framework.ToolToSystemToolDefinition(tool), true
}

// AddSystemMessageToolsToSystemMessage 在系统消息后追加工具使用说明。
func AddSystemMessageToolsToSystemMessage(
	framework SystemMessageToolsFramework,
	baseSystemMessage string,
	systemMessageTools []core.Tool,
) string {
	systemMessage := baseSystemMessage
	if len(systemMessageTools) > 0 {
		toolsSystemMessage := GenerateToolsSystemMessage(systemMessageTools, framework)
		systemMessage += "\n\n" + toolsSystemMessage
	}
	return systemMessage
}
