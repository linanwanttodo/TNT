// 文件用途：规则展示名工具（名称优先，否则按来源生成展示名）。
// 来源：core/llm/rules/rules-utils.ts
package rules

import (
	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// GetRuleDisplayName 返回规则展示名：优先 name，否则用来源展示名。
func GetRuleDisplayName(rule core.RuleMetadata) string {
	if rule.Name != "" {
		return rule.Name
	}
	return GetRuleSourceDisplayName(rule)
}

// GetRuleSourceDisplayName 按规则来源返回展示名；agentFile/colocated-markdown 取路径末两段。
func GetRuleSourceDisplayName(rule core.RuleMetadata) string {
	switch rule.Source {
	case ".tntrules":
		return "Project rules"
	case "default-chat":
		return "Default chat system message"
	case "default-plan":
		return "Default plan mode system message"
	case "default-agent":
		return "Default agent system message"
	case "json-systemMessage":
		return "System Message (JSON)"
	case "model-options-agent":
		return "Base System Agent Message"
	case "model-options-plan":
		return "Base System Plan Message"
	case "model-options-chat":
		return "Base System Chat Message"
	case "agentFile":
		if rule.SourceFile != "" {
			return util.GetLastNPathParts(rule.SourceFile, 2)
		}
		return "Agent file"
	case "colocated-markdown":
		if rule.SourceFile != "" {
			return util.GetLastNPathParts(rule.SourceFile, 2)
		}
		return "rules.md"
	case "rules-block":
		return "Rules Block"
	default:
		return rule.Source
	}
}
