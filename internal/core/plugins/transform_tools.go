// 把插件工具域 transform 接入工具注册表的 transform 管道，
// 插件模块加载/卸载后工具清单变换立即生效。
package plugins

import (
	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/tools"
)

func init() {
	tools.RegisterToolTransformSource("plugin-sdk", func() []tools.ToolTransformEntry {
		return []tools.ToolTransformEntry{{
			ID: "plugin-sdk",
			Apply: func(items []core.Tool, ctx tools.ToolTransformContext) []core.Tool {
				return ApplyPluginToolTransforms(items, TransformContext{
					Provider: ctx.Provider,
					Model:    ctx.Model,
					CodeMode: ctx.CodeMode,
				})
			},
		}}
	})
}
