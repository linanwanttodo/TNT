// 规则文件的路径工具：把规则名转成 .tnt/rules/<slug>.md。
// 来源：core/config/markdown/utils.ts
package markdown

import (
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/util"
	configyamlmarkdown "github.com/linanwanttodo/TNT/internal/packages/config_yaml/markdown"
)

// ruleFileExtension 对应 config-yaml 的 RULE_FILE_EXTENSION。
const ruleFileExtension = "md"

// sanitizeRuleName 复用 config-yaml 的同名清洗规则。
func sanitizeRuleName(name string) string {
	return configyamlmarkdown.SanitizeRuleName(name)
}

func createRelativeRuleFilePathParts(ruleName string) []string {
	safeRuleName := sanitizeRuleName(ruleName)
	return []string{".tnt", "rules", safeRuleName + "." + ruleFileExtension}
}

// CreateRelativeRuleFilePath 返回相对工作区的规则路径（.tnt/rules/<name>.md）。
func CreateRelativeRuleFilePath(ruleName string) string {
	return strings.Join(createRelativeRuleFilePathParts(ruleName), "/")
}

// CreateRuleFilePath 生成工作区 .tnt/rules 下某条规则的完整 URI 路径。
func CreateRuleFilePath(workspaceDir, ruleName string) string {
	parts := createRelativeRuleFilePathParts(ruleName)
	if strings.Contains(workspaceDir, "://") {
		return util.JoinPathsToURI(workspaceDir, parts...)
	}
	// 无 scheme 的普通目录路径（测试里传 "/workspace"）直接拼接。
	encoded := make([]string, len(parts))
	for i, part := range parts {
		encoded[i] = util.PathToURIPathSegment(part)
	}
	return strings.TrimRight(workspaceDir, "/") + "/" + strings.Join(encoded, "/")
}
