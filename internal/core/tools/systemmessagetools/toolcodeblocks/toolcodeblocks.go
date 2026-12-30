// Package toolcodeblocks 实现以 Markdown 代码块为载体的系统消息工具格式：
// 把工具定义渲染成 ```tool_definition 文本，并解析 ```tool 调用块。
// 来源：core/tools/systemMessageTools/toolCodeblocks/index.ts
package toolcodeblocks

import (
	"fmt"
	"sort"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	smt "github.com/linanwanttodo/TNT/internal/core/tools/systemmessagetools"
)

const (
	systemMessagePrefix = `You have access to tools. To call a tool, you MUST respond with EXACTLY the tool code block format shown below.

CRITICAL: Follow the exact syntax. Do not use XML tags, JSON objects, or any other format for tool calls.`

	systemMessageSuffix = `RULES FOR TOOL USE:
1. To call a tool, output a tool code block using EXACTLY the format shown above.
2. Always start the code block on a new line.
3. You can only call ONE tool at a time.
4. The tool code block MUST be the last thing in your response. Stop immediately after the closing fence.
5. Do NOT wrap tool calls in XML tags like <tool_call> or <function=...>.
6. Do NOT use JSON format for tool calls.
7. Do NOT invent tools that are not listed above.
8. If the user's request can be addressed with a listed tool, use it rather than guessing.
9. Do not perform actions with hypothetical files. Use tools to find relevant files.`

	exampleDynamicToolDefinition = "```tool_definition\n" +
		"TOOL_NAME: example_tool\n" +
		"TOOL_ARG: arg_1 (string, required)\n" +
		"Description of the first argument\n" +
		"END_ARG\n" +
		"TOOL_ARG: arg_2 (number, optional)\n" +
		"END_ARG\n" +
		"```"

	exampleDynamicToolCall = "```tool\n" +
		"TOOL_NAME: example_tool\n" +
		"BEGIN_ARG: arg_1\n" +
		"The value\n" +
		"of arg 1\n" +
		"END_ARG\n" +
		"BEGIN_ARG: arg_2\n" +
		"3\n" +
		"END_ARG\n" +
		"```"
)

// SystemMessageToolCodeblocksFramework 是代码块格式的工具框架实现。
type SystemMessageToolCodeblocksFramework struct{}

// NewSystemMessageToolCodeblocksFramework 构造代码块格式框架。
func NewSystemMessageToolCodeblocksFramework() *SystemMessageToolCodeblocksFramework {
	return &SystemMessageToolCodeblocksFramework{}
}

// 兼容弱模型：允许不带 ```tool 前缀的 tool_name: 起始写法。
func (f *SystemMessageToolCodeblocksFramework) AcceptedToolCallStarts() [][2]string {
	return [][2]string{
		{"```tool\n", "```tool\n"},
		{"tool_name:", "```tool\nTOOL_NAME:"},
	}
}

// ToolCallStateToSystemToolCall 把一次工具调用状态渲染回代码块文本。
func (f *SystemMessageToolCodeblocksFramework) ToolCallStateToSystemToolCall(state core.ToolCallState) string {
	parts := []string{"```tool"}
	parts = append(parts, fmt.Sprintf("TOOL_NAME: %s", state.ToolCall.Function.Name))
	if parsedArgs, ok := state.ParsedArgs.(map[string]any); ok {
		keys := make([]string, 0, len(parsedArgs))
		for arg := range parsedArgs {
			keys = append(keys, arg)
		}
		sort.Strings(keys)
		for _, arg := range keys {
			encoded, err := jsJSONEncode(parsedArgs[arg])
			if err != nil {
				// 与 TS 的 try/catch 对应：序列化失败时停止追加参数并保留已生成部分。
				fmt.Println("Failed to stringify json args", state.ParsedArgs)
				break
			}
			parts = append(parts, fmt.Sprintf("BEGIN_ARG: %s", arg))
			parts = append(parts, encoded)
			parts = append(parts, "END_ARG")
		}
	}
	// TODO - include tool call id for parallel. Confuses dumb models
	parts = append(parts, "```")
	return strings.Join(parts, "\n")
}

// HandleToolCallBuffer 逐块喂入解析状态并产出工具调用增量。
func (f *SystemMessageToolCodeblocksFramework) HandleToolCallBuffer(chunk string, state *smt.ToolCallParseState) (*core.ToolCallDelta, error) {
	return HandleToolCallBuffer(chunk, state)
}

// ToolToSystemToolDefinition 把工具 schema 渲染成 ```tool_definition 文本。
func (f *SystemMessageToolCodeblocksFramework) ToolToSystemToolDefinition(tool core.Tool) string {
	var b strings.Builder
	b.WriteString("```tool_definition\nTOOL_NAME: " + tool.Function.Name + "\n")

	if tool.Function.Description != "" {
		b.WriteString("TOOL_DESCRIPTION:\n" + tool.Function.Description + "\n")
	}

	if tool.Function.Parameters != nil {
		if propsRaw, hasProps := tool.Function.Parameters["properties"]; hasProps {
			if props, ok := propsRaw.(map[string]any); ok {
				required := toStringSet(tool.Function.Parameters["required"])
				keys := make([]string, 0, len(props))
				for key := range props {
					keys = append(keys, key)
				}
				sort.Strings(keys)
				for _, key := range keys {
					requiredText := "optional"
					if required[key] {
						requiredText = "required"
					}

					argType := "string"
					argDescription := ""
					if value, ok := props[key].(map[string]any); ok {
						if rawType, exists := value["type"]; exists {
							argType = fmt.Sprint(rawType)
						}
						if rawDesc, exists := value["description"]; exists {
							if desc, ok := rawDesc.(string); ok {
								argDescription = desc
							} else {
								argDescription = fmt.Sprint(rawDesc)
							}
						}
					}

					b.WriteString(fmt.Sprintf("TOOL_ARG: %s (%s, %s)\n", key, argType, requiredText))
					if argDescription != "" {
						b.WriteString(argDescription + "\n")
					}
					b.WriteString("END_ARG\n")
				}
			}
		}
	}

	b.WriteString("```")
	return strings.TrimSpace(b.String())
}

func (f *SystemMessageToolCodeblocksFramework) SystemMessagePrefix() string {
	return systemMessagePrefix
}

func (f *SystemMessageToolCodeblocksFramework) SystemMessageSuffix() string {
	return systemMessageSuffix
}

func (f *SystemMessageToolCodeblocksFramework) ExampleDynamicToolDefinition() string {
	return exampleDynamicToolDefinition
}

func (f *SystemMessageToolCodeblocksFramework) ExampleDynamicToolCall() string {
	return exampleDynamicToolCall
}

// CreateSystemMessageExampleCall 生成某个工具的示例调用块；prefix 通常来自 predefined 描述。
func (f *SystemMessageToolCodeblocksFramework) CreateSystemMessageExampleCall(toolName string, prefix string, exampleArgs []any) string {
	var b strings.Builder
	b.WriteString("```tool\nTOOL_NAME: " + toolName)
	for _, raw := range exampleArgs {
		argName, argValue, ok := exampleArgPair(raw)
		if !ok {
			continue
		}
		b.WriteString(fmt.Sprintf("\nBEGIN_ARG: %s\n%v\nEND_ARG", argName, argValue))
	}
	b.WriteString("\n```")

	return strings.TrimSpace(prefix) + "\n" + b.String()
}

func exampleArgPair(raw any) (string, any, bool) {
	switch pair := raw.(type) {
	case [2]any:
		return fmt.Sprint(pair[0]), pair[1], true
	case [2]string:
		return pair[0], pair[1], true
	case []any:
		if len(pair) >= 2 {
			return fmt.Sprint(pair[0]), pair[1], true
		}
	case []string:
		if len(pair) >= 2 {
			return pair[0], pair[1], true
		}
	}
	return "", nil, false
}

func toStringSet(raw any) map[string]bool {
	out := map[string]bool{}
	switch list := raw.(type) {
	case []string:
		for _, item := range list {
			out[item] = true
		}
	case []any:
		for _, item := range list {
			out[fmt.Sprint(item)] = true
		}
	}
	return out
}
