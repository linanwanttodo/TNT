// 把工具定义装配接入 config 包的传统 JSON 配置加载路径。
package tools

import (
	"context"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/config/profile"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

func init() {
	config.SetGetBaseToolDefinitionsHook(GetBaseToolDefinitions)
	config.SetSerializeToolHook(func(tool core.Tool) core.Tool {
		tool.EvaluateToolCallPolicy = nil
		return tool
	})
	profile.GetConfigDependentToolDefinitionsFn = func(ctx context.Context, params core.ConfigDependentToolParams) []core.Tool {
		defs, err := GetConfigDependentToolDefinitions(params)
		if err != nil {
			util.GetLogger().Warn("Failed to load config-dependent tool definitions", map[string]any{"error": err.Error()})
			return nil
		}
		return defs
	}
}
