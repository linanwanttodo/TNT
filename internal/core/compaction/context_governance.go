// 原生内置的上下文治理开关：工具结果压缩、上下文窗口管理、压缩生命周期保持
// 全部默认开启，可用环境变量关闭；不依赖任何外部插件或联网组件。
package compaction

import (
	"os"
	"strings"
)

func governanceDisabled(key string) bool {
	raw := strings.ToLower(strings.TrimSpace(os.Getenv(key)))
	switch raw {
	case "off", "0", "false", "no", "disabled":
		return true
	}
	return false
}

func governanceMasterEnabled() bool {
	return !governanceDisabled("TNT_CONTEXT_GOVERNANCE")
}

// ToolResultCompressionEnabled 控制大输出截断/落盘引用与旧结果清理，默认开启。
func ToolResultCompressionEnabled() bool {
	return governanceMasterEnabled() && !governanceDisabled("TNT_TOOL_RESULT_COMPRESSION")
}

// ContextWindowManagementEnabled 控制按预算分配与旧内容退化/微压缩，默认开启。
func ContextWindowManagementEnabled() bool {
	return governanceMasterEnabled() && !governanceDisabled("TNT_CONTEXT_WINDOW_MANAGEMENT")
}

// CompactionLifecycleHooksEnabled 控制压缩前钩子与压缩后状态恢复，默认开启。
func CompactionLifecycleHooksEnabled() bool {
	return governanceMasterEnabled() && !governanceDisabled("TNT_COMPACTION_HOOKS")
}
