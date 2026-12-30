// 规则文件的路径工具：把规则名转成 .tnt/rules/<slug>.md。
// 来源：core/config/markdown/utils.ts
package markdown

import (
	"regexp"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

// ruleFileExtension 对应 config-yaml 的 RULE_FILE_EXTENSION。
const ruleFileExtension = "md"

var (
	nonSlugChars  = regexp.MustCompile(`[^a-z0-9\s-]`)
	spaceRuns     = regexp.MustCompile(`\s+`)
	leadingDashes = regexp.MustCompile(`^-+`)
	trailDashes   = regexp.MustCompile(`-+$`)
)

// sanitizeRuleName 对应 config-yaml 的 sanitizeRuleName：
// 小写、去掉 [a-z0-9\s-] 之外的字符、空白转成连字符、去掉首尾连字符。
// shortcut: @tnt/config-yaml（batch 04）尚未落盘，先内联；落盘后改为调用 packages/config_yaml。
func sanitizeRuleName(name string) string {
	cleaned := strings.ToLower(name)
	cleaned = nonSlugChars.ReplaceAllString(cleaned, "")
	cleaned = spaceRuns.ReplaceAllString(cleaned, "-")
	cleaned = leadingDashes.ReplaceAllString(cleaned, "")
	cleaned = trailDashes.ReplaceAllString(cleaned, "")
	return cleaned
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
