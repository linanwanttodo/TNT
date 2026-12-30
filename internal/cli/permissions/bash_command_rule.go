// CLI 权限包的再导出：bash 命令规则实现在 internal/core/permissions。
// 保留 CLI 旧的导入路径；新代码应直接从 core 包导入。
//
// 来源：extensions/cli/src/permissions/bashCommandRule.ts
package permissions

import coreperm "github.com/linanwanttodo/TNT/internal/core/permissions"

// CommandSegments 按命令分隔符（引号/转义/替换感知）切分命令行。
func CommandSegments(command string) []string {
	return coreperm.CommandSegments(command)
}

// HasRedirection 报告命令片段是否包含重定向。
func HasRedirection(segment string) bool {
	return coreperm.HasRedirection(segment)
}

// NormalizeSegmentForDeny 把片段规范化为拒绝匹配用的形式。
func NormalizeSegmentForDeny(segment string) []string {
	return coreperm.NormalizeSegmentForDeny(segment)
}

// IsCommandRiskyAlone 报告片段是否必须整行授权才能覆盖。
func IsCommandRiskyAlone(segment string) bool {
	return coreperm.IsCommandRiskyAlone(segment)
}

// HasConfigDefinedGitCommand 报告命令是否调用了配置定义的 git 别名。
func HasConfigDefinedGitCommand(command any) bool {
	return coreperm.HasConfigDefinedGitCommand(command)
}

// HasUnsafeShapeArguments 报告片段是否带有形状规则不应覆盖的参数。
func HasUnsafeShapeArguments(segment string) bool {
	return coreperm.HasUnsafeShapeArguments(segment)
}

// BashCommandMatches 判断命令是否满足 allow 规则（形状规则不会覆盖危险子命令）。
func BashCommandMatches(command, pattern string) bool {
	return coreperm.BashCommandMatches(command, pattern)
}

// BashCommandMatchesAnySegment 判断带有多段的命令是否有任一段满足规则。
func BashCommandMatchesAnySegment(command, pattern string) bool {
	return coreperm.BashCommandMatchesAnySegment(command, pattern)
}
