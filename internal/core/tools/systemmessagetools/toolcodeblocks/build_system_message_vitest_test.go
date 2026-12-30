// 系统消息工具生成测试，使用工具代码块框架作为具体实现。
// 来源：core/tools/systemMessageTools/toolCodeblocks/buildSystemMessage.vitest.ts
package toolcodeblocks

import (
	"regexp"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/tools/systemmessagetools"
)

func sharedToolFields(tool *core.Tool) {
	tool.DisplayTitle = "DUD"
	tool.Group = "DUD"
	tool.Readonly = true
	tool.Type = "function"
}

func TestCreateSystemMessageExampleCallNoArgs(t *testing.T) {
	framework := NewSystemMessageToolCodeblocksFramework()
	result := framework.CreateSystemMessageExampleCall("test_tool", "Use this tool to test things", nil)
	for _, want := range []string{"Use this tool to test things", "```tool", "TOOL_NAME: test_tool", "```"} {
		if !strings.Contains(result, want) {
			t.Errorf("result missing %q:\n%s", want, result)
		}
	}
}

func TestCreateSystemMessageExampleCallWithArgs(t *testing.T) {
	framework := NewSystemMessageToolCodeblocksFramework()
	result := framework.CreateSystemMessageExampleCall("test_tool", "Use this tool to test things", []any{
		[]any{"arg1", "value1"},
		[]any{"arg2", "value2"},
	})
	for _, want := range []string{
		"Use this tool to test things",
		"```tool",
		"TOOL_NAME: test_tool",
		"BEGIN_ARG: arg1",
		"value1",
		"END_ARG",
		"BEGIN_ARG: arg2",
		"value2",
	} {
		if !strings.Contains(result, want) {
			t.Errorf("result missing %q:\n%s", want, result)
		}
	}
}

func TestCreateSystemMessageExampleCallMultilineValue(t *testing.T) {
	framework := NewSystemMessageToolCodeblocksFramework()
	multiline := "value\nwith\nmultiple\nlines"
	result := framework.CreateSystemMessageExampleCall("test_tool", "Use this tool to test things", []any{
		[]any{"arg1", multiline},
	})
	for _, want := range []string{"BEGIN_ARG: arg1", multiline, "END_ARG"} {
		if !strings.Contains(result, want) {
			t.Errorf("result missing %q:\n%s", want, result)
		}
	}
}

func TestGenerateToolsSystemMessageEmpty(t *testing.T) {
	framework := NewSystemMessageToolCodeblocksFramework()
	if got := systemmessagetools.GenerateToolsSystemMessage(nil, framework); got != "" {
		t.Errorf("GenerateToolsSystemMessage(nil) = %q, want empty", got)
	}
}

func TestGenerateToolsSystemMessageWithSystemMessageDescriptions(t *testing.T) {
	framework := NewSystemMessageToolCodeblocksFramework()
	customDescription := "This is test tool 1's system message description"
	tools := []core.Tool{{
		Function: core.ToolFunction{
			Name:        "test_tool1",
			Description: "Test tool 1 description",
			Parameters: map[string]any{
				"type":       "object",
				"properties": map[string]any{},
				"required":   []any{},
			},
		},
		SystemMessageDescription: &core.ToolSystemMessageDescription{Prefix: customDescription},
	}}
	sharedToolFields(&tools[0])

	result := systemmessagetools.GenerateToolsSystemMessage(tools, framework)

	if !strings.Contains(result, systemmessagetools.ToolInstructionsTag) {
		t.Errorf("result missing tool instructions tag:\n%s", result)
	}
	if !strings.Contains(result, customDescription) {
		t.Errorf("result missing custom description:\n%s", result)
	}
	if !strings.Contains(result, systemmessagetools.CloseTag(systemmessagetools.ToolInstructionsTag)) {
		t.Errorf("result missing closing tag:\n%s", result)
	}
	if !regexp.MustCompile(`(?i)tools are available to you`).MatchString(result) {
		t.Errorf("result missing tools available section:\n%s", result)
	}
}

func TestGenerateToolsSystemMessageWithoutSystemMessageDescriptions(t *testing.T) {
	framework := NewSystemMessageToolCodeblocksFramework()
	toolName := "test_tool2"
	toolDesc := "Test tool 2 description"
	paramDesc := "Parameter 1 description"
	tools := []core.Tool{{
		Function: core.ToolFunction{
			Name:        toolName,
			Description: toolDesc,
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"param1": map[string]any{
						"type":        "string",
						"description": paramDesc,
					},
				},
				"required": []any{"param1"},
			},
		},
	}}
	sharedToolFields(&tools[0])

	result := systemmessagetools.GenerateToolsSystemMessage(tools, framework)

	for _, want := range []string{
		"TOOL_NAME: " + toolName,
		"TOOL_DESCRIPTION:",
		toolDesc,
		"TOOL_ARG: param1 (string, required)",
		paramDesc,
	} {
		if !strings.Contains(result, want) {
			t.Errorf("result missing %q:\n%s", want, result)
		}
	}
	if !regexp.MustCompile(`(?i)additional tool definitions`).MatchString(result) {
		t.Errorf("result missing dynamic tools section:\n%s", result)
	}
}

func TestGenerateToolsSystemMessageHandlesMixedTools(t *testing.T) {
	framework := NewSystemMessageToolCodeblocksFramework()
	customMsg := "Custom system message"
	tools := []core.Tool{
		{
			Function: core.ToolFunction{
				Name:        "tool_with_description",
				Description: "Tool description",
				Parameters: map[string]any{
					"type":       "object",
					"properties": map[string]any{},
					"required":   []any{},
				},
			},
			SystemMessageDescription: &core.ToolSystemMessageDescription{Prefix: customMsg},
		},
		{
			Function: core.ToolFunction{
				Name:        "tool_without_description",
				Description: "Another tool description",
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"param1": map[string]any{
							"type":        "string",
							"description": "Parameter description",
						},
					},
					"required": []any{"param1"},
				},
			},
		},
	}
	sharedToolFields(&tools[0])
	sharedToolFields(&tools[1])

	result := systemmessagetools.GenerateToolsSystemMessage(tools, framework)

	if !strings.Contains(result, customMsg) {
		t.Errorf("result missing custom message:\n%s", result)
	}
	if !strings.Contains(result, "TOOL_NAME: tool_without_description") {
		t.Errorf("result missing dynamic tool name:\n%s", result)
	}
	if !regexp.MustCompile(`(?i)tools are available to you`).MatchString(result) {
		t.Errorf("result missing tools available section:\n%s", result)
	}
	if !regexp.MustCompile(`(?i)additional tool definitions`).MatchString(result) {
		t.Errorf("result missing dynamic tools section:\n%s", result)
	}
	if count := strings.Count(result, "TOOL_NAME: tool_with_description"); count != 1 {
		t.Errorf("TOOL_NAME: tool_with_description occurrences = %d, want 1", count)
	}
}

func TestGenerateToolsSystemMessageIncludesExampleDefinitionAndCall(t *testing.T) {
	framework := NewSystemMessageToolCodeblocksFramework()
	tools := []core.Tool{{
		Function: core.ToolFunction{
			Name:        "test_tool",
			Description: "Test description",
			Parameters: map[string]any{
				"type":       "object",
				"properties": map[string]any{},
				"required":   []any{},
			},
		},
	}}
	sharedToolFields(&tools[0])

	result := systemmessagetools.GenerateToolsSystemMessage(tools, framework)

	for _, want := range []string{"```tool_definition", "TOOL_NAME: example_tool", "```tool"} {
		if !strings.Contains(result, want) {
			t.Errorf("result missing %q:\n%s", want, result)
		}
	}
	if !regexp.MustCompile(`(?i)example.*tool definition`).MatchString(result) {
		t.Errorf("result missing example definition section:\n%s", result)
	}
	if !regexp.MustCompile(`(?i)called like this`).MatchString(result) {
		t.Errorf("result missing example call section:\n%s", result)
	}
}

func TestAddSystemMessageToolsToSystemMessageNoTools(t *testing.T) {
	framework := NewSystemMessageToolCodeblocksFramework()
	baseMessage := "This is the base system message"
	result := systemmessagetools.AddSystemMessageToolsToSystemMessage(framework, baseMessage, nil)
	if result != baseMessage {
		t.Errorf("result = %q, want %q", result, baseMessage)
	}
}

func TestAddSystemMessageToolsToSystemMessageAppends(t *testing.T) {
	framework := NewSystemMessageToolCodeblocksFramework()
	baseMessage := "This is the base system message"
	toolName := "test_tool"
	tools := []core.Tool{{
		Function: core.ToolFunction{
			Name:        toolName,
			Description: "Test description",
			Parameters: map[string]any{
				"type":       "object",
				"properties": map[string]any{},
				"required":   []any{},
			},
		},
	}}
	sharedToolFields(&tools[0])

	result := systemmessagetools.AddSystemMessageToolsToSystemMessage(framework, baseMessage, tools)
	if !strings.HasPrefix(result, baseMessage) {
		t.Errorf("result does not start with base message: %q", result)
	}
	if !strings.Contains(result, systemmessagetools.ToolInstructionsTag) {
		t.Errorf("result missing tool instructions tag:\n%s", result)
	}
	if !strings.Contains(result, "TOOL_NAME: "+toolName) {
		t.Errorf("result missing tool name:\n%s", result)
	}
}
