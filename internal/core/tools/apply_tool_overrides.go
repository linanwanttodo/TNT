// 文件用途：把配置里的工具覆盖（描述、显示名、动作短语、系统消息描述或禁用）
// 应用到工具列表；同时提供 chat-completion 工具层面的覆盖版本。
//
// 来源：core/tools/applyToolOverrides.ts
package tools

import (
	"fmt"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	config_yaml "github.com/linanwanttodo/TNT/internal/packages/config_yaml"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas"
)

// ToolOverride 是带必填 name 的工具覆盖条目（对应 TS 的 ToolOverride）。
type ToolOverride struct {
	Name string
	schemas.ToolOverrideConfig
}

// ApplyToolOverridesResult 是覆盖结果与配置校验错误。
type ApplyToolOverridesResult struct {
	Tools  []core.Tool
	Errors []config_yaml.ConfigValidationError
}

// ApplyToolOverrides 把覆盖应用到工具列表，返回新列表与不匹配工具的警告。
func ApplyToolOverrides(tools []core.Tool, overrides []ToolOverride) ApplyToolOverridesResult {
	if len(overrides) == 0 {
		return ApplyToolOverridesResult{Tools: tools, Errors: []config_yaml.ConfigValidationError{}}
	}
	errorsList := make([]config_yaml.ConfigValidationError, 0)
	toolsByName := make(map[string]core.Tool, len(tools))
	order := make([]string, 0, len(tools))
	for _, tool := range tools {
		name := tool.Function.Name
		if _, exists := toolsByName[name]; !exists {
			order = append(order, name)
		}
		toolsByName[name] = tool
	}

	for _, override := range overrides {
		tool, found := toolsByName[override.Name]
		if !found {
			available := make([]string, 0, len(order))
			for _, name := range order {
				if _, still := toolsByName[name]; still {
					available = append(available, name)
				}
			}
			errorsList = append(errorsList, config_yaml.ConfigValidationError{
				Fatal: false,
				Message: fmt.Sprintf(`Tool override "%s" does not match any known tool. Available tools: %s`,
					override.Name, strings.Join(available, ", ")),
			})
			continue
		}
		if override.Disabled != nil && *override.Disabled {
			delete(toolsByName, override.Name)
			continue
		}
		updated := tool
		if override.Description != nil {
			updated.Function.Description = *override.Description
		}
		if override.DisplayTitle != nil {
			updated.DisplayTitle = *override.DisplayTitle
		}
		if override.WouldLikeTo != nil {
			updated.WouldLikeTo = *override.WouldLikeTo
		}
		if override.IsCurrently != nil {
			updated.IsCurrently = *override.IsCurrently
		}
		if override.HasAlready != nil {
			updated.HasAlready = *override.HasAlready
		}
		if override.SystemMessageDescription != nil {
			prefix := ""
			if override.SystemMessageDescription.Prefix != nil {
				prefix = *override.SystemMessageDescription.Prefix
			} else if tool.SystemMessageDescription != nil {
				prefix = tool.SystemMessageDescription.Prefix
			}
			var exampleArgs []any
			if override.SystemMessageDescription.ExampleArgs != nil {
				exampleArgs = make([]any, 0, len(override.SystemMessageDescription.ExampleArgs))
				for _, entry := range override.SystemMessageDescription.ExampleArgs {
					exampleArgs = append(exampleArgs, entry)
				}
			} else if tool.SystemMessageDescription != nil {
				exampleArgs = tool.SystemMessageDescription.ExampleArgs
			}
			updated.SystemMessageDescription = &core.ToolSystemMessageDescription{
				Prefix:      prefix,
				ExampleArgs: exampleArgs,
			}
		}
		toolsByName[override.Name] = updated
	}

	result := make([]core.Tool, 0, len(toolsByName))
	for _, name := range order {
		if tool, ok := toolsByName[name]; ok {
			result = append(result, tool)
		}
	}
	return ApplyToolOverridesResult{Tools: result, Errors: errorsList}
}

// ApplyChatCompletionToolOverrides 把 YAML 配置的工具提示词覆盖应用到 chat-completion 工具列表。
func ApplyChatCompletionToolOverrides(
	tools []core.Tool,
	overrides map[string]schemas.ToolOverrideConfig,
) []core.Tool {
	if overrides == nil {
		return tools
	}
	filtered := make([]core.Tool, 0, len(tools))
	for _, tool := range tools {
		if override, ok := overrides[tool.Function.Name]; ok && override.Disabled != nil && *override.Disabled {
			continue
		}
		filtered = append(filtered, tool)
	}
	result := make([]core.Tool, 0, len(filtered))
	for _, tool := range filtered {
		override, ok := overrides[tool.Function.Name]
		if !ok || override.Description == nil || *override.Description == "" {
			result = append(result, tool)
			continue
		}
		updated := tool
		updated.Function.Description = *override.Description
		result = append(result, updated)
	}
	return result
}
