// 文件用途：规则过滤与系统消息拼接（alwaysApply/globs/regex/目录归属、规则策略、文件内容提取）。
// 来源：core/llm/rules/getSystemMessageWithRules.ts
package rules

import (
	"log"
	"regexp"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	llmutils "github.com/linanwanttodo/TNT/internal/core/llm/utils"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// matchesGlobs 判断路径是否匹配 glob（支持 ! 负向模式与数组混合）。
func matchesGlobs(filePath string, globs any) bool {
	if globs == nil {
		return true
	}

	if pattern, ok := globs.(string); ok {
		if strings.HasPrefix(pattern, "!") {
			return !minimatch(filePath, pattern[1:])
		}
		return minimatch(filePath, pattern)
	}

	raw := stringSlice(globs)
	if raw == nil {
		return false
	}

	positive := make([]string, 0, len(raw))
	negative := make([]string, 0, len(raw))
	for _, g := range raw {
		if strings.HasPrefix(g, "!") {
			negative = append(negative, g[1:])
		} else {
			positive = append(positive, g)
		}
	}

	if len(positive) == 0 {
		for _, pattern := range negative {
			if minimatch(filePath, pattern) {
				return false
			}
		}
		return true
	}

	matched := false
	for _, pattern := range positive {
		if minimatch(filePath, pattern) {
			matched = true
			break
		}
	}
	if !matched {
		return false
	}
	for _, pattern := range negative {
		if minimatch(filePath, pattern) {
			return false
		}
	}
	return true
}

// stringSlice 把 TS 侧 string[] 形态的 any 归一为 []string（支持 []string 与 []any）。
func stringSlice(v any) []string {
	switch s := v.(type) {
	case []string:
		return s
	case []any:
		out := make([]string, 0, len(s))
		for _, item := range s {
			if str, ok := item.(string); ok {
				out = append(out, str)
			}
		}
		return out
	default:
		return nil
	}
}

// contentMatchesRegex 判断内容是否匹配任一正则（无正则时视为匹配；非法正则返回 false）。
func contentMatchesRegex(fileContent string, regex any) bool {
	if pattern, ok := regex.(string); ok {
		re, err := regexp.Compile(pattern)
		if err != nil {
			log.Printf("Invalid regex pattern: %s %v", pattern, err)
			return false
		}
		return re.MatchString(fileContent)
	}

	patterns := stringSlice(regex)
	if patterns == nil {
		return false
	}
	if len(patterns) == 0 {
		return true
	}
	for _, pattern := range patterns {
		re, err := regexp.Compile(pattern)
		if err != nil {
			log.Printf("Invalid regex pattern: %s %v", pattern, err)
			continue
		}
		if re.MatchString(fileContent) {
			return true
		}
	}
	return false
}

// isFileInDirectory 判断 filePath 是否位于 directoryPath 目录（按末段目录名匹配，兼容相对/绝对路径）。
func isFileInDirectory(filePath, directoryPath string) bool {
	normalizedFilePath := strings.ReplaceAll(filePath, "\\", "/")
	normalizedDirPath := strings.ReplaceAll(directoryPath, "\\", "/")

	normalizedFilePath = strings.TrimPrefix(normalizedFilePath, "file://")
	normalizedDirPath = strings.TrimPrefix(normalizedDirPath, "file://")

	dirPathParts := strings.Split(normalizedDirPath, "/")
	dirName := dirPathParts[len(dirPathParts)-1]

	return strings.Contains(normalizedFilePath, dirName+"/")
}

// isRootLevelRule 判断规则是否根级（无源文件或在 .tnt/ 目录下）。
func isRootLevelRule(rule core.RuleWithSource) bool {
	return rule.SourceFile == "" || strings.Contains(rule.SourceFile, ".tnt/")
}

// isGlobalRule 判断规则是否全局生效（alwaysApply: true，或根级且无 globs/regex 且非 alwaysApply:false）。
func isGlobalRule(rule core.RuleWithSource) bool {
	if rule.AlwaysApply != nil && *rule.AlwaysApply {
		return true
	}
	if isRootLevelRule(rule) && rule.Globs == nil && rule.Regex == nil &&
		(rule.AlwaysApply == nil || *rule.AlwaysApply) {
		return true
	}
	return false
}

// checkGlobsAndRegex 在给定文件集合里检查 globs 与内容正则。
func checkGlobsAndRegex(rule core.RuleWithSource, filePaths []string, fileContents map[string]string) bool {
	matchingFiles := filePaths
	if rule.Globs != nil {
		matchingFiles = make([]string, 0, len(filePaths))
		for _, filePath := range filePaths {
			if matchesGlobs(filePath, rule.Globs) {
				matchingFiles = append(matchingFiles, filePath)
			}
		}
	}

	if len(matchingFiles) == 0 {
		return false
	}

	if rule.Regex != nil {
		for _, filePath := range matchingFiles {
			content := fileContents[filePath]
			if content == "" {
				continue
			}
			if contentMatchesRegex(content, rule.Regex) {
				return true
			}
		}
		return false
	}

	return true
}

// ShouldApplyRule 判断规则在给定文件集合、策略与文件内容下是否应被应用。
func ShouldApplyRule(rule core.RuleWithSource, filePaths []string, rulePolicies RulePolicies, fileContents map[string]string) bool {
	policy := rulePolicies[rule.Name]
	if policy == RulePolicyOff {
		return false
	}

	if isGlobalRule(rule) {
		return true
	}

	if len(filePaths) == 0 {
		return false
	}

	isRootRule := isRootLevelRule(rule)
	if !isRootRule && rule.SourceFile != "" {
		ruleDirectory := util.GetCleanURIPath(rule.SourceFile)
		lastSlashIndex := strings.LastIndex(ruleDirectory, "/")
		ruleDirPath := ""
		if lastSlashIndex != -1 {
			ruleDirPath = ruleDirectory[:lastSlashIndex]
		}

		filesInRuleDirectory := make([]string, 0, len(filePaths))
		for _, filePath := range filePaths {
			if isFileInDirectory(filePath, ruleDirPath) {
				filesInRuleDirectory = append(filesInRuleDirectory, filePath)
			}
		}

		return checkGlobsAndRegex(rule, filesInRuleDirectory, fileContents)
	}

	if rule.AlwaysApply != nil && !*rule.AlwaysApply && rule.Globs == nil && rule.Regex == nil {
		return false
	}

	return checkGlobsAndRegex(rule, filePaths, fileContents)
}

// GetApplicableRules 从消息与上下文中提取文件路径/内容，筛出适用的规则。
func GetApplicableRules(
	userMessage *core.ChatMessage,
	rules []core.RuleWithSource,
	contextItems []core.ContextItemWithID,
	rulePolicies RulePolicies,
) []core.RuleWithSource {
	var filePathsFromMessage []string
	if userMessage != nil {
		filePathsFromMessage = llmutils.ExtractPathsFromCodeBlocks(util.RenderChatMessage(*userMessage))
	}

	filePathsFromContextItems := make([]string, 0, len(contextItems))
	for _, item := range contextItems {
		if item.URI != nil && item.URI.Type == "file" && item.URI.Value != "" {
			filePathsFromContextItems = append(filePathsFromContextItems, item.URI.Value)
		}
	}

	allFilePaths := append(append([]string{}, filePathsFromMessage...), filePathsFromContextItems...)

	fileContents := map[string]string{}
	for _, item := range contextItems {
		if item.URI != nil && item.URI.Type == "file" && item.URI.Value != "" {
			fileContents[item.URI.Value] = item.Content
		}
	}

	if userMessage != nil {
		messageContent := util.RenderChatMessage(*userMessage)
		for _, path := range filePathsFromMessage {
			if fileContents[path] == "" {
				if blockContent, ok := llmutils.ExtractContentFromCodeBlock(messageContent, path); ok && blockContent != "" {
					fileContents[path] = blockContent
				}
			}
		}
	}

	applicableRules := make([]core.RuleWithSource, 0, len(rules))
	for _, rule := range rules {
		if ShouldApplyRule(rule, allFilePaths, rulePolicies, fileContents) {
			applicableRules = append(applicableRules, rule)
		}
	}
	return applicableRules
}

// GetRuleID 返回规则标识：slug 优先，其次 sourceFile、name、source。
func GetRuleID(rule core.RuleMetadata) string {
	if rule.Slug != "" {
		return rule.Slug
	}
	if rule.SourceFile != "" {
		return rule.SourceFile
	}
	if rule.Name != "" {
		return rule.Name
	}
	return rule.Source
}

// GetSystemMessageWithRules 生成拼接了适用规则的系统消息，并返回已应用规则元数据。
func GetSystemMessageWithRules(
	baseSystemMessage string,
	userMessage *core.ChatMessage,
	availableRules []core.RuleWithSource,
	contextItems []core.ContextItemWithID,
	rulePolicies RulePolicies,
) (string, []core.RuleMetadata) {
	appliedRules := GetApplicableRules(userMessage, availableRules, contextItems, rulePolicies)
	var b strings.Builder
	b.WriteString(baseSystemMessage)
	for _, rule := range appliedRules {
		if b.Len() > 0 {
			b.WriteString("\n\n")
		}
		b.WriteString(rule.Rule)
	}

	ruleMetadata := make([]core.RuleMetadata, 0, len(appliedRules))
	for _, rule := range appliedRules {
		ruleMetadata = append(ruleMetadata, rule.RuleMetadata)
	}

	return b.String(), ruleMetadata
}

// minimatch 等价于 minimatch(filePath, pattern)（默认选项，匹配任意一个展开后的模式）。
func minimatch(filePath, pattern string) bool {
	for _, expanded := range expandBraces(pattern) {
		if matchGlobSegments(expanded, filePath) {
			return true
		}
	}
	return false
}

// expandBraces 展开 {a,b} 花括号为多个模式（minimatch 的 brace expansion）。
func expandBraces(pattern string) []string {
	open := strings.IndexByte(pattern, '{')
	if open == -1 {
		return []string{pattern}
	}
	depth := 0
	closeIdx := -1
	var parts []string
	start := open + 1
	for i := open; i < len(pattern); i++ {
		switch pattern[i] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				closeIdx = i
				parts = append(parts, pattern[start:i])
			}
		case ',':
			if depth == 1 {
				parts = append(parts, pattern[start:i])
				start = i + 1
			}
		}
		if closeIdx != -1 {
			break
		}
	}
	if closeIdx == -1 {
		return []string{pattern}
	}
	prefix := pattern[:open]
	suffix := pattern[closeIdx+1:]
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		combined := prefix + part + suffix
		out = append(out, expandBraces(combined)...)
	}
	return out
}

// matchGlobSegments 按路径段做 glob 匹配，** 可匹配零个或多个目录段。
func matchGlobSegments(pattern, filePath string) bool {
	patSegs := strings.Split(pattern, "/")
	pathSegs := strings.Split(filePath, "/")
	return matchSegments(patSegs, pathSegs)
}

func matchSegments(pat, path []string) bool {
	if len(pat) == 0 {
		return len(path) == 0
	}
	if pat[0] == "**" {
		if matchSegments(pat[1:], path) {
			return true
		}
		// 默认 dot:false，** 不吞掉以 . 开头的段
		if len(path) > 0 && !strings.HasPrefix(path[0], ".") && matchSegments(pat, path[1:]) {
			return true
		}
		return false
	}
	if len(path) == 0 {
		return false
	}
	if !matchSegment(pat[0], path[0]) {
		return false
	}
	return matchSegments(pat[1:], path[1:])
}

// matchSegment 匹配单个路径段（* ? 与字符类，默认不匹配前导点）。
func matchSegment(pattern, segment string) bool {
	if strings.HasPrefix(segment, ".") && !strings.HasPrefix(pattern, ".") {
		return false
	}
	var b strings.Builder
	b.WriteString("^")
	for i := 0; i < len(pattern); i++ {
		c := pattern[i]
		switch c {
		case '*':
			b.WriteString("[^/]*")
		case '?':
			b.WriteString("[^/]")
		case '[':
			end := strings.IndexByte(pattern[i+1:], ']')
			if end == -1 {
				b.WriteString(regexp.QuoteMeta("["))
				continue
			}
			class := pattern[i+1 : i+1+end]
			if strings.HasPrefix(class, "!") {
				class = "^" + class[1:]
			}
			b.WriteString("[")
			b.WriteString(class)
			b.WriteString("]")
			i += end + 1
		default:
			b.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	b.WriteString("$")
	re, err := regexp.Compile(b.String())
	if err != nil {
		return false
	}
	return re.MatchString(segment)
}
